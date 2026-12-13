# PRD — `FibCPUGPU` : moteur hybride exact (`1B`–`100B`) et streaming parallèle de Fibonacci (`4` piliers, `0 CU` local par défaut)

Version `1.2` (spécification normative finale pour lancement du développement — `/grill-me` autonome clos sur `52` décisions, `8` Preuves de Concept et dossier 4 piliers `09`, discipline `IA-R1`–`IA-R5`) · 2026-12-13 · Spécification normative déposée dans [`FibCPUGPU/PRD.md`](PRD.md) au sein du monorepo [`agbruneau/Fibonacci`](../README.md).

> **Sources techniques et PoCs ancrés** : [Index `FibCPUGPU`](README.md) · [Analyse des solutions candidates](ANALYSE_SOLUTIONS_CANDIDATES.md) · [Dossier 01 — Infrastructure & baselines](dossiers/01-infrastructure-et-baselines.md) · [Dossier 02 — Algorithmes exacts `100B`](dossiers/02-algorithmes-exacts-100b.md) · [Dossier 03 — Listes & streaming `0..100B`](dossiers/03-listes-contigues-et-streaming.md) · [Dossier 04 — PoC socle C++20, RAM & contrats](dossiers/04-poc-architecture-et-contrats.md) · [Dossier 05 — PoC CUDA `sm_120` 3×64b & DAG](dossiers/05-poc-cuda-3p64-et-dag.md) · [Dossier 06 — PoC `sci-stream`, `stride` & formats](dossiers/06-poc-streaming-sci-et-formats.md) · [Dossier 07 — PoC Google Colab CPU](dossiers/07-poc-colab-cpu-et-coexecution.md) · [Dossier 08 — Audit algorithmes `FibCPU` & PoC-8](dossiers/08-audit-algorithmes-fibcpu.md) · [Dossier 09 — Colab GPU & orchestration 4 piliers](dossiers/09-colab-gpu-et-orchestration-4-piliers.md) · [Analyse comparative du monorepo](../architecture/analyse-comparative-et-decision.md) · [`AGENTS.md`](../AGENTS.md).
>
> **Discipline épistémique stricte (`IA-R1`, `IA-R3`)** : **`[MESURÉ]`** = mesure directe sur cet hôte ou relevé certifié du monorepo (`01`, `03`, `08`, `09`) ; **`[MESURÉ PoC]`** = mesure directe des 8 prototypes compilés et exécutés en conditions réelles (`04`–`08`) ; **`[VÉRIFIÉ]`** = preuve par script arithmétique exact (`GMP mpn_sqr`, `math/big`, Binet `Decimal` 120–250 chiffres, `ProbablyPrime(0)`, concordance bit-à-bit/XOR) ou audit direct du code source ; **`[PROJETÉ]`** = extrapolation analytique explicitement ancrée sur les mesures physiques de l'hôte et des VMs Colab. Les unités SI (`Ko`, `Mo`, `Go`, `Po`, `Eo`, $10^3$) et IEC (`Kio`, `Mio`, `Gio`, `Pio`, `Eio`, $2^{10}$) sont strictement distinguées partout.

---

## 1. Contexte, finalité, séparation normative des régimes (`P1`, `P2a`, `P2b`) et objectifs mesurables (`O1`–`O7`)

### 1.1 Contexte et constats mesurés sur l'hôte de référence

L'hôte local de référence (`Intel Core Ultra 9 275HX` 24 cœurs `8P+16E` sans SMT ni AVX-512, `63,38 Gio` DDR5-5600 / `31,03 Gio` WSL2 par défaut, `NVIDIA GeForce RTX 5080 Laptop GPU` `sm_120` `60 SM` / `15,920 Gio` GDDR7 dont `14,692 Gio` libres → garde `13,51 Gio`, lien PCIe `Gen 5 ×8` `28,65 Go/s` avec **`asyncEngineCount = 1`** et recouvrement calcul/DMA `85,5 %`, unique NVMe `SK hynix` `953,87 Gio` / `1 024,2 Go` dont `C:` **`515,6 Gio` / `553,6 Go` libres**, `G:` étant un montage virtuel `FAT32` Google Drive `[MESURÉ]`) bute sur deux murs dans les approches existantes du monorepo :

1. **Blocage exact à `50B` et `100B` en local (`exit 4` `[MESURÉ]`)** : `FibCPU` rejette `50B` (`74,00 Gio`) et `100B` (`146,74 Gio`, `largeWordPools` capé à `4,00 Gio`) ; `FibGPU cpu-flint` rejette `50B` en WSL2 par défaut (`42,43 Gio > 29,43 Gio`) et `100B` même sur l'hôte entier (`74,25–84,86 Gio > 57,04 Gio`) ; `FibGPU cuda-ntt` (mots 48 bits + 2 tampons NTT + pool `1,5 S`) plafonne exactement à `max_supported_n = 37 119 342 902` (`12,54 Gio`) et rejette `50B` (`18,12 Gio`) et `100B` (`36,23 Gio`).
2. **Listes contiguës mono-thread et absence de moteur streaming $O(1)$** : `FibCPU/internal/fibonacci/list.go`, `FibGPU/engines/cpu-flint` et `FibGPU/engines/cuda/src/takahashi.cu:run_cuda_list_range` itèrent les plages sur **1 seul cœur CPU** sans tuilage L1d et sans partage algébrique multi-jalons (`Milestone DAG`).

**Finalité de `FibCPUGPU/`** : livrer l'architecture composite **`C3 + C4 + C5`** sous un **orchestrateur Go `1.26+` stdlib sans dépendance tierce** et un **socle natif C++20 / CUDA `13.0` unifié**, capable d'exploiter jusqu'à **4 piliers de calcul** pour la liste de Fibonacci à `100B` (**Pilier 1 : CPU local** ; **Pilier 2 : GPU local `RTX 5080 sm_120`** ; et en jalon opt-in `J5` **Pilier 3 : CPU Google Colab `0..3` VMs** + **Pilier 4 : GPU Google Colab `0..1` VM `t4|l4|a100|h100|g4`**). Sur `J0`–`J4` (et par défaut en `J5`), `--target local` (`0 CU`) demeure l'unique défaut inviolable : il calcule et certifie `F(1B)`, `F(10B)`, `F(50B)` et `F(100B)` (`13,9716 Go` exacts) **100 % en local (`0 CU`)** — y compris sous WSL2 `31,03 Gio` sans `.wslconfig` grâce à l'éviction `O_DIRECT` — et traite les listes exactes `[A..B]`, stridées `Q^Δ` et intégrales `0..100B` en temps réel. Le jalon optionnel post-`J4` (**`J5`**) ouvre `--target colab` et `--target hybrid` (4 piliers, zéro TPU) pour le palier **`C(0)` Full-VRAM** (`A100`/`H100`), les plages `range [100B..100B+W]` in-HBM (`16,164 > 15,92 Gio` RTX 5080), la double certification multi-architecture `< 2 Ko` et l'extension `250B`/`500B`.

### 1.2 Séparation normative des trois régimes (`P1`, `P2a`, `P2b`) et preuve du mur $\Theta(N^2)$

Toute conversion décimale complète en base 10 ($O(M(B)\log B)$) est **bannie** de `FibCPUGPU/`. De plus, la liste exacte complète `0..N` en limbes `uint64` obéit à la somme quadratique prouvée par équirépartition de Weyl (`[VÉRIFIÉ]`, [Dossier 03](dossiers/03-listes-contigues-et-streaming.md#L18-L66)) :
$$V_{\text{ceil}}(N) = \sum_{k=0}^{N} \left\lceil \frac{k\log_2\varphi}{64} \right\rceil \times 8 = \frac{\log_2\varphi}{16}\,N^2 + \left(4 + \frac{\log_2\varphi}{16}\right)N + o(N) \approx 0{,}04339012\,N^2 \text{ octets}$$
soit **`43,39 Po`** (`1B`), **`4,34 Eo`** (`10B`), **`108,48 Eo`** (`50B`) et **`433,90 Eo`** (`100B`, trafic mémoire naïf $3\times = \mathbf{1{,}30\text{ Zo}}$), exigeant **`39,25 ans`** à `100B` même en ALU L1d 24 cœurs pur à `0` trafic DRAM (`545,6 ans` DDR5 `75,6 Go/s`, `6 422–8 184 ans` NVMe `[PROJETÉ]`). En conséquence, `FibCPUGPU` impose normativement trois régimes distincts :

| Régime | Sous-commandes | Représentation par terme | Complexité | Contrôle pré-vol |
|---|---|---|---|---|
| **`P1` — Jalons exacts & DAG** | `calc`, `list` | Exacte `"FIBC"` v1 + `sci` `O(1)` + preuve `< 2 Ko` | $O(M(N)\log N)$ réduit de `-35,83 %` sur `{1B,10B,50B,100B}` | RAM (`"ram"` / `"spill-odirect"`), VRAM `13,51 Gio`, disque `C:` |
| **`P2a` — Sous-plages exactes & stridé** | `range`, `stride` | Exacte `"FIBC"` v1 ou `sci` `O(1)` | $\Theta(W\cdot B)$ (`range`) · $\Theta(M L_B \log\min(L_\Delta, L_B))$ (`stride`) | Garde $\Theta(N^2)$ `10 Go` (sauf `--force-large`) + marge disque `max(10 %, 4 Gio)` + rejet `FAT32`/`G:` |
| **`P2b` — Parcours intégral `0..N` en $O(1)$** | `stream` | Bornée $O(1)$ : `digest` 3-hash, `"FIBS"` v1, `"FIBM"` v1, `sci` | **$\Theta(N)$ strict**, $O(1)$ RAM/thread | `digest` par défaut (`0 o` disque) ; export `-o` soumis à la garde disque `C:` (`exit 4` à `100B` si `> 498 Go`) |

**Principe directeur de construction avec l'IA (`IA-R1`–`IA-R5`)** : tout livrable de `FibCPUGPU/` applique les cinq règles normatives du monorepo (héritées du précédent `FibGPU/PRD.md` en historique Git `a85b4cb~1` et synthétisées dans [`analyse-comparative-et-decision.md`](../architecture/analyse-comparative-et-decision.md)), détaillées en § 8.1 : preuve exécutable obligatoire (`IA-R1`), exercice du binaire compilé réel via *Feature Map* (`IA-R2`), séparation stricte *Builder ≠ Grader* (`IA-R3`), verrouillage dur des *One-Way Doors* (`IA-R4`), et conversion de chaque correction en contrôle déterministe `PASS/FAIL` validé rouge → vert (`IA-R5`).

### 1.3 Objectifs mesurables (`O1`–`O7`)

| ID | Objectif mesurable | Cible chiffrée et contrat de preuve (`IA-R1`) |
|---|---|---|
| **`O1`** | **Calcul exact local `1B..100B` (`0 CU`)** | Calculer et certifier `F(1B)`, `F(10B)`, `F(50B)` et `F(100B)` localement sous `<= 12,0 Gio` VRAM (`< 13,51 Gio`), en mode `"ram"` (`<= 28,80 Gio` si `MemAvailable >= 33 Gio`) **et** en mode `"spill-odirect"` (`<= 20,72 Gio` sous WSL2 `31,03 Gio` sans `.wslconfig`), avec repli `C(iii)` Bailey `<= 2,2 Gio` VRAM et repli CPU `C2` (`<= 28,80 Gio`). |
| **`O2`** | **Ordonnancement multi-jalons `Milestone DAG` (`C4`)** | Produire `fibcpugpu list 1B,10B,50B,100B` (`13 971 618 624 o`, `4/4` preuves `< 2 Ko`) en réduisant les éléments NTT de `-35,83 %` (`11,090G` vs `17,281G`) et en démontrant un gain mur `>= 25 %` vs 4 calculs indépendants (cible recalibrée PoC-3 : `8,53 s` calcul+PCIe `"ram"` / `10,94 s` `"spill-odirect"` pré-alloué `posix_fallocate` `[PROJETÉ]`), avec gestion exacte des listes non triées et doublons. |
| **`O3`** | **Listes exactes parallèles `P2a` (`range` & `stride`)** | Atteindre `>= 3 500 termes/s` en `range --format none\|sci` à `1B` sur 24 cœurs (`L1-Tiled` `S=1024, K=256`, mesuré `4 024 t/s` en PoC) et `100 %` de parité bit-à-bit sur les 4 régimes `stride` (`Δ ∈ [1,12]`, `[13,92]`, `>= 93` $Q^\Delta$, DAG) avec garde pré-vol $\Theta(N^2)$ (`exit 4`). |
| **`O4`** | **Streaming `P2b` `0..100B` en $O(1)$ (`C5` Mode 3)** | Parcourir `0..100B` sur RTX 5080 en `< 50 ms` (`mod 2^64` brut), `< 450 ms` (`mod 2^64` + digest 3-hash, PoC `411,8 ms`), `< 2,0 s` (`sci P <= 18`, PoC `1,80 s`) et `< 3,5 s` (`sci P = 34`, PoC `3,10 s`), avec **`0` dérive d'arrondi décimal** (`Q64.64`/`Q116.76` + `BF256` + `BF512`), saturation GDDR7 `> 800 Go/s` (`Leapfrog Q^32` / `smem 32×33`) et repli CPU 24T AVX2 bit-à-bit identique. |
| **`O5`** | **Exactitude non tautologique & formats canoniques** | Parité SHA-256 `"FIBC"` v1 bit-à-bit avec `FibCPU` et `FibGPU` (`1M..10B`), formats auto-descriptifs `"FIBS"` v1 et `"FIBM"` v1 avec pied `SHA-256`, protocole IPC `protocol_version = 3` (`< 2 048 o`/jalon, `8` premiers hors `39` `FORBIDDEN_PRIMES`, $P_{\text{miss}} \le 1{,}60\times 10^{-72}$, sentinelle `tail_zero_ok`, renommage atomique post-`PROOF`), et digest parallèle 3-hash invariant topologiquement et sensible aux permutations. |
| **`O6`** | **Isolation monorepo, qualité & intégration (`tests/`, `cockpit/`, `J5` 4 piliers Colab CPU+GPU)** | Module Go `0-dep` verrouillé (`10` paquets / `11` arêtes en `J0`–`J4`, `11` / `12` en `J5`), couverture Go `>= 90,0 %`, `0` alerte lint/vuln, `11` invariants mécanisés, intégration `J4` dans `tests/` (`0 CU` + palier `ultra`) et `cockpit/` (`AGENTS.md`), et jalon opt-in `J5` `--target colab\|hybrid` (Colab CPU `K <= 3` + Colab GPU `<= 1` `t4\|l4\|a100\|h100\|g4`, `C(0)` Full-VRAM, `NoColabTPU`, `SessionGuard`/`ClusterGuard`, `0` orphelin, défaut `0 CU` inviolable). |
| **`O7`** | **Discipline de vérification IA (`IA-R1`–`IA-R5`)** | Dossier de preuve exécutable par ticket/jalon (`IA-R1`), `contracts/feature_map.md` (`FM-01`..`FM-32`) + skill `.agents/skills/fibcpugpu-verify/SKILL.md` rejoués sur binaire compilé (`IA-R2`), revue indépendante *Builder ≠ Grader* (`IA-R3`), blocages durs *One-Way Doors* (`IA-R4`), et boucle *Correction → Check* rouge → vert (`IA-R5`). |

---

## 2. Positionnement dans `agbruneau/Fibonacci`, garanties d'isolation et registre des 52 décisions `/grill-me`

### 2.1 Positionnement et garanties d'isolation dans le monorepo

`FibCPUGPU/` constitue le **quatrième laboratoire autonome** de `agbruneau/Fibonacci` aux côtés de `FibCPU/` (Go pur Clean Architecture, `<= 10B`), `FibPolyglotte/` (4 langages stdlib, `<= 10B`) et `FibGPU/` (FLINT/cuFFT/NTT 2×48b local `<= 37,1B` + GPU Colab `A100`/`G4`/`H100`). Il s'en distingue par : (1) le franchissement local `0 CU` de `50B` et `100B` sur GPU `16 Gio` + RAM `31–64 Gio`, (2) le `Milestone DAG` multi-jalons, (3) les listes parallèles `L1-Tiled`, `stride` $Q^\Delta$ et `stream 0..100B`, et (4) l'orchestration opt-in `J5` des **4 piliers** (`Local CPU + Local GPU + Colab CPU + Colab GPU`) incluant `C(0)` Full-VRAM (`A100`/`H100`) et le sharding 3-hash N-voies.

**Garanties d'isolation (`One-Way Door`, `IA-R4`)** :
- **`MonorepoIsolation`** : sur `J0`–`J3`, zéro création, modification ou suppression dans `FibCPU/`, `FibGPU/`, `FibPolyglotte/`, `cockpit/`, `tests/`, `architecture/`, `scripts/` et la racine ; en `J4`, seules les extensions chirurgicales documentées en § 7 sont apportées à `tests/` et `cockpit/` ; `.agents/skills.json` n'est **jamais** créé.
- **`ZeroNeighborInternalImports`** : `FibCPUGPU/` n'importe aucun paquet `internal/` d'un autre sous-projet ; toute parité croisée invoque les binaires compilés en boîte noire (`../FibCPU/fibcalc`, `../FibGPU/build/fibgpu`).
- **`SEC-CU-01` (`0 CU` par défaut)** : sur `J0`–`J4`, zéro symbole Colab dans `FibCPUGPU/` (`ZeroColabAndZeroCU`) ; sur `J5` opt-in, tout code Colab (CPU et GPU) réside exclusivement dans la feuille pure `internal/colab` isolée par `TestZeroCULocalPaths` (interdisant `--target colab` et `--target hybrid` hors `internal/cli` / `internal/colab`) + `NoColabTPU`, et `--target local` reste l'unique défaut immuable (`tests/` conserve `ErrColabForbidden`).
- **`NoBase10Residuals`** : zéro conversion binaire vers chaîne décimale complète dans le code de production.

### 2.2 Registre complet des 52 décisions `/grill-me` pré-arbitrées (`GM-SYS`, `GM-EXACT`, `GM-STREAM`, `GM-COLAB`, `GM-FIBCPU`)

Aucune option architecturale ne reste ouverte. Les 52 décisions ci-dessous sont définitives et normatives :

#### Socle système, mémoire et contrats monorepo ([Dossier 04](dossiers/04-poc-architecture-et-contrats.md))

| ID | Décision normative tranchée | Source PoC |
|---|---|---|
| **`GM-SYS-01`** | **Socle natif 100 % C++20 unifié** (`g++ 13.3+` / `nvcc 13.0`, `-std=c++20 -O3 -march=haswell -mavx2 -mbmi2 -madx -pthread`), partageant `engines/common/*.hpp` entre `fibcpugpu-cpu(.exe)` et `fibcpugpu-cuda` (`0` FFI). **Rust et Mojo définitivement écartés.** | PoC-1 ABBA 24T (`04` § 2) |
| **`GM-SYS-02`** | **Politique RAM adaptative 3 paliers sur `MemAvailable`** : `>= 33 Gio` → `"ram"` (`28,80 Gio`, `+0,00 s`) ; `[23, 33) Gio` (WSL2 `31,03 Gio`) → `"spill-odirect"` (éviction `c` + `S_a` avec pré-allocation normative `posix_fallocate`, pic **`20,72 Gio`**, `Δ Cached = +0,0 Mio`, **`+2,41 s`** recalibrés sous `C(ii-b)` `5,09 s` [`+3,74 s` fichier neuf ; `+2,31 s` sur la base pré-PoC-3 `1,37 s`/premier de PoC-2], zéro `.wslconfig` requis) ; `< 23 Gio` → pré-vol `exit 4`. | PoC-2 CUDA+NVMe (`04` § 3, `05` § 1.5) |
| **`GM-SYS-03`** | **Topologie locale Windows/WSL2 & bascule `--engine auto`** : `build/fibcpugpu(.exe)` exécute `fibcpugpu-cpu(.exe)` en local et relaie `--engine cuda\|auto` via `wsl.exe -e` direct (zéro shell) dès **`N >= 100M`** sur `calc`/`list` (`>= 10M` inchangé sur `stream`, recalibré par `GM-FIBCPU-03`). Défaut `0 CU` absolu (`J0`–`J4` zéro Colab ; `J5` opt-in CPU+GPU + `hybrid` 4 piliers via `GM-COLAB-01`–`12`, zéro TPU). | Audit monorepo + PoC-8 (`04` § 4.1, `07` § 6, `08` § 2.5, `09`) |
| **`GM-SYS-04`** | **Grammaire CLI manuelle** (zéro `flag` stdlib), `8` sous-commandes noyau (`calc`, `list`, `range`, `stride`, `stream`, `verify`, `bench`, `doctor`, + `colab` en `J5`), entiers stricts `^[0-9]+([KMB])?$` (majuscules uniquement), exclusions mutuelles en `exit 2`. | Audit `FibGPU` (`04` § 4.2) |
| **`GM-SYS-05`** | **Schémas `--json` fermés `schema_version = 1`** (`snake_case`, `SetEscapeHTML(false)`, `memory_mode`, `compute_ms`/`verify_ms`/`wall_ms`, zéro champ `"colab"` en local). | Audit `FibGPU`/`cockpit` (`04` § 4.3) |
| **`GM-SYS-06`** | **Codes de sortie `{0, 2, 3, 4, 5}`** et `stderr` mono-ligne `fibcpugpu: ...` exposant `max_supported_n=`, `requested_bytes=`, `free_bytes=`, `mem_available_bytes=`, `disk_required_bytes=`, `disk_free_bytes=` pour `exitnorm.go`. | Audit `exitnorm.go` (`04` § 4.4) |
| **`GM-SYS-07`** | **Tolérance `2>&-`** (écritures `stderr` jamais fatales) et **`EPIPE`/`SIGPIPE` → arrêt worker + purge `.tmp`/`spill` + `exit 4`** (zéro troncature silencieuse `exit 0`). | Audit `check.sh` (`04` § 4.5) |
| **`GM-SYS-08`** | **Sécurité `SEC-EXEC-01`/`SEC-FS`/`SEC-CU-01` & `AGENTS.md`** : zéro invocation shell AST, renommage atomique post-`PROOF`, rejet `FAT32`/`G:` (`> 4 Gio` et tout `--spill-dir`), `0600 O_EXCL`, zéro base 10. | Audit invariants (`04` § 4.6) |
| **`GM-SYS-09`** | **DAG Go `0-dep` verrouillé** (`go 1.26`, `0` `require`, `0` `go.sum`) : bijection exacte **`10` paquets / `11` arêtes / `4` feuilles pures** en `J0`–`J4` (et `11` / `12` / `5` en `J5` avec `internal/colab`, `GM-COLAB-08`). | Audit `arch_test` (`04` § 4.7) |
| **`GM-SYS-10`** | **Portes qualité** : `Makefile`, `scripts/tools.env` (`golangci-lint@v2.15.0`, `govulncheck@v1.7.0`), `scripts/check.ps1` (PS 5.1 ASCII 7 bits LF), `scripts/check.sh` (`-race`, `>= 90,0 %`, `2>&-`), `scripts/check-wsl.sh`, `11` invariants mécanisés. | Audit scripts (`04` § 4.8) |
| **`GM-SYS-11`** | **Intégration `tests/` (`J4`, `0 CU`)** : `ApproachFibCPUGPU`, cibles `fibcpugpu:cpu` (`10B`) et `fibcpugpu:cuda` (`100B`), 4e palier opt-in `TierUltra` (`FIB_TEST_TIER=ultra` : `50B`/`100B` `< 2 Ko` + `stream 0..1B`). | Audit `tests/` (`04` § 4.9) |
| **`GM-SYS-12`** | **Intégration `cockpit/` (`J4`, `0 CU`)** : adaptateur boîte noire `cockpit/internal/adapters/fibcpugpu/`, `ModuleFibCPUGPU` dans `exitnorm.go`, onglet `Experts → FibCPUGPU` conforme Black Dark Blueprint (`AGENTS.md`). | Audit `cockpit/` (`04` § 4.10) |

#### Moteur exact CUDA 3×64 bits, `Milestone DAG` et protocole IPC ([Dossier 05](dossiers/05-poc-cuda-3p64-et-dag.md))

| ID | Décision normative tranchée | Source PoC |
|---|---|---|
| **`GM-EXACT-01`** | **Réduction modulaire `sm_120`** : **Goldilocks PTX** pour $p_1$ (`345,25 G-mulmod/s`, `+18,6 %`) ; **Montgomery 64b `c_128`-safe** pour $p_2$ (`289,49`, `+39,3 %` micro / `+6,5–20,5 %` NTT) et $p_3$ (`291,61`, `+51,0 %` micro / `+7,4 %` NTT), twiddles pré-convertis `×R`, données en domaine standard (`0` passe `to_mont`/`from_mont`). | PoC-3 `sm_120` (`05` § 1.1) |
| **`GM-EXACT-02`** | **Papillon Winograd-5 & 4-step *in-place*** : `5` mulmods ($c_0=-1/4, c_1, d_1, d_2$), $N_1 = 2^{\lfloor k/2 \rfloor} = c_1 c_2 \le 128$, $N_2 = 5\cdot r_1\cdot 1024$, roundtrip fusionné `1024` en `8,25 Kio` smem (`0` transposition globale). | PoC-3 GMP `0` écart (`05` § 1.2–1.3) |
| **`GM-EXACT-03`** | **Twiddles hybrides `81 960` octets (`80,04 Kio`)** : `__constant__` base-256 `c_omega_pow[2][4][256]` (`16 384 o`) + `c_r5` (`40 o`) + `d_tw_m[m_row/2]` (`<= 65 536 o` à `5·2^28`). | PoC-3 (`05` § 3) |
| **`GM-EXACT-04`** | **Sentinelle GPU obligatoire `k_check_tail_zero`** sur `[2L..N-1]` après chaque NTT inverse, avant D2H (`0,78–3,40 ms`). Tout bit non nul avorte en **`exit 3`**. | PoC-3 injection 1-bit (`05` § 1.3–1.4) |
| **`GM-EXACT-05`** | **Sélection VRAM 3 paliers sur `V_budget = min(0,92·free, free - 1 Gio)`** (seuil PCIe réel $B^* = 43{,}5 > 28{,}65\text{ Go/s}$) : **`>= 12,5 Gio` → `C(ii-b)` Karatsuba `5·2^27` (`12,0 Gio`, `5,09 s`)** ; `[10,8, 12,5)` → `C(i)` Direct `5·2^28` (`10,4 Gio`, `5,78 s`) ; `< 10,8 Gio` ou `n > 100B` → `C(iii)` Bailey (`<= 2,2 Gio`, `13,00 s`). | PoC-3 balayage `10 Gio` (`05` § 1.4–1.5) |
| **`GM-EXACT-06`** | **Politique RAM adaptative alignée `GM-SYS-02`** : `>= 33 Gio` → `"ram"` (`28,80 Gio`, `8,53 s` DAG) ; `[23, 33)` → `"spill-odirect"` (`20,72 Gio`, pré-allocation `posix_fallocate` **`+2,41 s` → `7,50 s` `50B→100B` / `10,94 s` DAG** ; `+3,74 s` → `12,27 s` fichier neuf) ; `< 23 Gio` → `exit 4`. | PoC-2 + PoC-3 (`04` § 3, `05` § 1.5) |
| **`GM-EXACT-07`** | **Contrat planificateur `Milestone DAG`** : `MaxSmallN = 93` (avec `L(93)` en 2 limbes, sans `F(94)` `u64`), `MaxAddDelta = 64`, `MinMultBase = 32`, relais `5`-lisses + trie binaire + DP `{2^a, 3·2^a, 5·2^a}` + *liveness* (`refCnt == 0`). | PoC-4 Go 5/5 suites (`05` § 2) |
| **`GM-EXACT-08`** | **Ordre & doublons en `list`** : `none`/`sci` toujours restitués dans l'ordre `Requested` ; `bin` vers `-o` seekable par offsets Binet précalculés + `pwrite` (`O(1)` RAM) ; `bin` vers `stdout` pipe non-monotone tamponné `<= 256 Mio`, sinon rejet statique **`exit 2`**. | PoC-4 (`05` § 3.1) |
| **`GM-EXACT-09`** | **Protocole IPC JSONL `protocol_version = 3` multi-jalons** : `INIT → (COMMIT_ITEM → CHALLENGE_ITEM → PROOF_ITEM)* → DONE`, `<= 2 048 o`/ligne (`1 063 o`/jalon mesuré), Miller–Rabin 7 bases côté worker. | PoC-4 (`05` § 3.2) |
| **`GM-EXACT-10`** | **Table exacte des `39` `FORBIDDEN_PRIMES`** : `36` `FibGPU` (incluant déjà $p_1$ en `[0]`) + $p_2$ `[36]` + $p_3$ `[37]` + $10^9+7$ `[38]`, tous vérifiés premiers distincts (`ProbablyPrime(0)`). | PoC-4 (`05` § 3.3) |
| **`GM-EXACT-11`** | **Garde `top_limb` pré-`COMMIT` & atomicité post-`PROOF`** : contrôle `64*(L-1)+bitlen(top_limb) == predicted_bitlen` avant `COMMIT_ITEM` (`exit 3` sinon) ; écriture `<dir>/.fibcpugpu-<pid>-<rand>.tmp` puis `os.Rename` + `fsync(parent_dir)` uniquement après `DONE`. | PoC-4 (`05` § 3.4, `04` § 4.6) |
| **`GM-EXACT-12`** | **Budget consolidé `1B..100B`** : `13,9716 Go` exacts en `8,53 s` calcul+PCIe (`10,94 s` `"spill-odirect"` pré-alloué `posix_fallocate` / `12,27 s` neuf, `~11–17 s` wall), `<= 12,0 Gio` VRAM, `28,80`/`20,72 Gio` RAM, $P_{\text{miss}} \le 1{,}60\times 10^{-72}$/jalon, `0 CU`. | PoC-2 + PoC-3 + PoC-4 (`05` § 3) |

#### Streaming `sci`/`mod`, `stride` et formats binaires ([Dossier 06](dossiers/06-poc-streaming-sci-et-formats.md))

| ID | Décision normative tranchée | Source PoC |
|---|---|---|
| **`GM-STREAM-01`** | **Contrat ASCII `sci` strict** : `"0"` pour $n=0$, `<d>e+<exp>` (`P=1`), `<d>.<P-1>e+<exp>` (`2 <= P <= 34`), exposant `>= 2` chiffres zéro-padés, arrondi IEEE *half-to-even*. | PoC-5 `0/214 244` écarts (`06` § 1.2) |
| **`GM-STREAM-02`** | **Moteur `sci-stream` décimal-prêt** : préfixe exact `u256` (`n <= 250`), `Q64.64` (`u128`, `P <= 18`, `E_BOUND = 2^22`, `42` bits garde) et `Q116.76` (`u192`, `19 <= P <= 34`, `E_BOUND = 2^24`, `52` bits garde), ancrage `BigFloat<4>` + `INV_POW10_2J` (`40×512b`) tous les `L_anchor = 65 536`, division magique par `10`, repli ponctuel `BigFloat<8>` (`512` bits, `0` hit sur `100B`). | PoC-5 `55,68` / `32,22 G/s` (`06` § 1) |
| **`GM-STREAM-03`** | **Aiguillage `stride` (`A..B --step Δ`)** : `Δ == 0 → exit 2` ; `Δ > B - A` → `{F(A)}` ; `[1, 12]` → `L1-Tiled` (`S=1024, K=256`) ; `[13, 92]` → $Q^\Delta$ 1-limbe fusionné 1-passe (`1,514 ms/chk`) ; `>= 93` et $L_\Delta < 0{,}5 L_B^{0{,}8}$ ($M \ge 4P$) → $Q^\Delta$ 3 produits asymétriques NTT ; sinon Fast Doubling // / DAG. | PoC-6 `100 %` bit-à-bit (`06` § 2) |
| **`GM-STREAM-04`** | **Format `"FIBC"` v1 multi-trames** strictement identique au monorepo (`24 o` en-tête LE + `8L o` limbes canoniques, `0` payload pour $n=0$). | Monorepo (`06` § 3.1) |
| **`GM-STREAM-05`** | **Format `"FIBS"` v1 (`--format sci-bin`)** : en-tête `32 o` LE + blocs de 64 termes (`delta_exp10_mask u64` + mantisses décimales déjà arrondies `8/16 o`, `0` collision TMD) + pied `SHA-256` `32 o`. | PoC-6D `PASS` (`06` § 3.2) |
| **`GM-STREAM-06`** | **Format `"FIBM"` v1 (`--format mod`)** : en-tête `32 o` LE (`word_bytes ∈ {4,8}`, `modulus_id ∈ {0..4}`) + résidus LE contigus + pied `SHA-256` `32 o`. | PoC-6D `PASS` (`06` § 3.3) |
| **`GM-STREAM-07`** | **Digest parallèle canonique `{xor64, sum64, indexed_mix_xor64}`** via `splitmix64(k ^ splitmix64(val_k))` : invariant CPU `1..24T` ≡ GPU `BlockAdd`/`Leapfrog` et détecte les permutations (`37/64` bits). | PoC-6C 7-voies (`06` § 4) |
| **`GM-STREAM-08`** | **Garde pré-vol $\Theta(N^2)$ & espace disque `C:` (`exit 4`)** : `D_req` exact sans débordement `u64`, marge `R_safe = max(10 %·F_free, 4 Gio)`, plafond `10 Go` sur `range`/`stride --format bin` sans `--force-large`, rejet `FAT32`/`G:`. | Audit `sysinfo` (`06` § 5.1) |
| **`GM-STREAM-09`** | **I/O `O_DIRECT` + `ftruncate`** : `Ordered Ring Buffer` `2P` slots alignés `4 Kio` (`4 Mio`/slot), dernier bloc complété à `4 Kio` puis `ftruncate(fd, exact_bytes)` + `fsync` + `os.Rename` (repli auto si `EINVAL`). | PoC-6 (`06` § 5.2) |
| **`GM-STREAM-10`** | **Politique `zstd` & signaux flux** : `zstd -1 -T0` autorisé uniquement sur `stream --format sci` (`3,40×`/`2,68×`) et `--format bin` (`.fibc.zst`) ; **rejeté statiquement (`exit 2`)** sur `stream --format digest\|sci-bin\|mod` (`1,0000×`) ; `EPIPE → exit 4`, `2>&-` silencieux. | Mesures `zstd` (`06` § 5.3) |

#### Google Colab CPU + GPU & orchestration 4 piliers (`J5`, [Dossier 07](dossiers/07-poc-colab-cpu-et-coexecution.md) & [Dossier 09](dossiers/09-colab-gpu-et-orchestration-4-piliers.md))

| ID | Décision normative tranchée | Source PoC |
|---|---|---|
| **`GM-COLAB-01`** | **`--target local` (`0 CU`) défaut immuable** ; sur `J0`–`J4` (`10/11`, `ZeroColabAndZeroCU`), zéro code Colab. En `J5`, tout code Colab (CPU + GPU + `hybrid`) vit dans la feuille pure `internal/colab` (`11/12`), verrouillée par **`TestZeroCULocalPaths`** (bannissant `--target colab` et `--target hybrid` hors `cli`/`colab`) et `ErrColabForbidden` (`tests/`). | PoC-7 + Audit `09` (`07` § 6.1, `09` § 5) |
| **`GM-COLAB-02`** | **Portabilité binaire CPU + GPU vérifiée** : CPU Colab (`0/6` AVX-512, Xeon `sha_ni = 0`) → `-march=haswell -mavx2 -mbmi2 -madx`, CPUID `SHA-NI`, `--high-mem` requis `> 10B`. GPU Colab → image mesurée **Ubuntu `24.04.4`, `glibc 2.39`, CUDA `13.0` (`nvcc 13.0.88`), pilote `580.82.07`** (`[MESURÉ 876e576]`), fatbinary `fibcpugpu-cuda` (`--cudart static`, `sm_75;80;89;90;120 + compute_90`) directement portable ; **`T4` (`12 Gio` RAM std) exige `--high-mem` dès `N > 10B`**. | PoC-7 + `876e576` (`07` § 2, `09` § 1) |
| **`GM-COLAB-03`** | **`P1` exact `1B..100B+` sur Colab CPU + GPU (`J5`)** : Colab CPU High-RAM (`0,26 CU/h`) = repli économique + oracle `< 2 Ko` (`~0,0184 CU` à `100B`) ; Colab GPU (`t4\|l4\|a100\|h100\|g4`) = accélération haute capacité (`A100` `80 Gio` VRAM / `167 Gio` RAM ouvrant `C(0)` Full-VRAM et `250B`/`500B` sans spill) + oracle multi-architecture (`sm_75/80/89/90` × `sm_120` local) à preuve **`< 2 Ko`** sans téléchargement WAN `8,68 Go` (`+7,60 CU` sur `A100`). | PoC-7 + Audit `09` (`07` § 4.3, `09` § 1–4) |
| **`GM-COLAB-04`** | **Orchestration `P1` `Milestone DAG` (`C4`) & seuils honnêtes** : zéro transfert d'état intermédiaire WAN (`4,34 Go` `F(50B)` = `29,9 min` upload). Zéro délestage DAG d'un jalon isolé sur hôte RTX 5080 (`8,53 s < T_setup`). Sous `--target hybrid` avec Colab GPU, délégation rentable sur **lots de `M >= 6` jalons indépendants** (`-16,7 %` à `-45,9 %` `[PROJETÉ]`) ou pour double certification croisée `< 2 Ko`. | PoC-7 + Modèle `09` (`07` § 5.2, `09` § 4) |
| **`GM-COLAB-05`** | **Rejet statique (`exit 2`) de `--format bin` (`"FIBC"` v1) sur `range`/`stride` sous `--target colab\|hybrid`** (mur WAN `4,16 Mo/s` → `0,048 t/s` à `1B`, `34,8 min/terme` à `100B`). Sharding pondéré `Local + K_cpu (0..3) + K_gpu (0..1)` autorisé en `--format none\|sci\|digest` (débloquant **`range [100B..100B+W]` en HBM** sur `L4`/`A100`/`H100` où `16,164 > 15,92 Gio` RTX 5080). | PoC-7 + Modèle `09` (`07` § 3, `09` § 4) |
| **`GM-COLAB-06`** | **Rejet statique (`exit 2`) des exports fichiers `stream` (`sci`, `sci-bin`, `mod`, `41–330 h` WAN) sous `--target colab\|hybrid`** ; seul **`--format digest`** (`24 o`/worker, `{xor64, sum64, indexed_mix_xor64}`) est autorisé en mode `colab` (CPU/GPU) et `hybrid` 4 piliers (sur un seul `0..100B`, la RTX 5080 `0,41–3,10 s` bat le provisionnement Colab `25–45 s` ; gain mur net dès `>= 1,83T` `sci P=34` ou `>= 84B` sur hôte sans GPU local). | PoC-7 + Modèle `09` (`07` § 5.1, `09` § 4) |
| **`GM-COLAB-07`** | **Contrat CLI opt-in `J5` (`local\|colab\|hybrid`), `ClusterGuard` & `SEC-EXEC-01`** : `--target <local\|colab\|hybrid>`, `--accelerator <cpu\|t4\|l4\|a100\|h100\|g4\|auto>` (`colab`), `--workers <1..3>` (CPU seul), `--colab-gpu <none\|t4\|l4\|a100\|h100\|g4>` + `--colab-cpu-workers <0..3>` (`hybrid`), `--high-mem`, `--remote-build`, `--max-cu`, `--keep` (`1` seule VM Colab totale), `--colab-config`, `--allow-wan-export`. **`NoColabTPU`** (TPUs `v5e1`/`v6e1` → `exit 2`). `ClusterGuard` armé pré-`new`, `Close()` sous `WithoutCancel(30s)`, `StopAll` 2 passes `[?]`, invocation directe `wsl.exe -e /usr/bin/env` (`0` shell), bloc JSON `"colab"` `omitempty`. | PoC-7 + `876e576` (`07` § 6.2, `09` § 5) |
| **`GM-COLAB-08`** | **Séquencement jalon `J5` (`T16`–`T19`)** : `J0`–`J4` restent 100 % locaux (`0 CU`, `10/11`). `J5` s'organise en **`4` tickets atomiques `T16`–`T19`** (`FM-27`–`FM-32`, DAG **`11/12`** inchangé), `100 %` CI Go à `0 CU`, smoke gates opt-in CPU (`<= 0,01 CU`) et GPU (`<= 0,15 CU`), hors `tests/`, derrière *One-Way Door* `SEC-CU-01` dans `cockpit/`. | PoC-7 + Audit `09` (`07` § 6.5, `09` § 5) |
| **`GM-COLAB-09`** | **Profils GPU Colab, `--high-mem` par accélérateur & aiguillage VRAM 6 sous-paliers** : liste blanche stricte normalisée `lower → UPPER` (`T4\|L4\|A100\|H100\|G4`) avant `colab new --gpu` (bloque le fallback silencieux `A100`) ; `auto` conservateur (`cpu` `< 100M` ou `--engine cpu`, `l4` `100M..100B`, `a100` `> 100B`, jamais `g4`/`h100`). `--high-mem` activé sur `a100` (`80 Gio` / `167 Gio`), requis sur `cpu`/`t4` si `N > 10B`, ignoré + warning sur `l4`/`g4`/`h100`. Aiguillage unifié sur `V_budget` à `100B` : **`>= 40,0 Gio` → `C(0-direct)` (`38,89 Gio`, `0` PCIe)** ; `[35,0, 40,0)` → **`C(0-kara)` (`33,89 Gio`, `0` PCIe)** ; `[15,5, 35,0)` → **`C(i)+` (`14,64 Gio` `L4`)** ; `[12,5, 15,5)` → `C(ii-b)` ; `[10,8, 12,5)` → `C(i)` ; `< 10,8` → `C(iii)` Bailey (seuils `C(0)` abaissés à `20,5`/`18,0 Gio` à `50B` → `L4` en `C(0)`). | `876e576` + Modèle `09` (`09` § 2, § 5) |
| **`GM-COLAB-10`** | **Déploiement CUDA Colab à 2 niveaux (fatbinary par défaut + `--remote-build` repli, `SEC-EXEC-01`)** : par défaut, `EnsureBinaryDeployed` déploie le fatbinary local `build/fibcpugpu-cuda` (`--cudart static`, `sm_75;80;89;90;120 + compute_90`, cache SHA-256, économise `~50,2 s` / `+0,18 CU` sur `A100` `[MESURÉ]`). `--remote-build` (opt-in explicite **et** repli auto si binaire absent ou dérive `glibc`/`CUDA`) archive `engines/common` + `engines/cuda` via `os.OpenRoot`, vérifie `/tmp/fibcpugpu/.build-<sha16>` et compile `nvcc -arch=native` (`CUDA 12.x/13.x`), sans shell hôte (`NoShellInjection`). | `876e576` + `09` (`09` § 3) |
| **`GM-COLAB-11`** | **Orchestration 4 piliers (`--target hybrid`), concurrence réelle & file *pull-queue*** : plafond dur `<= 1` VM GPU Colab (`HTTP 503` mesuré au-delà) + `0..3` VMs CPU Colab (concurrence mixte GPU+CPU à valider en `T19` avec gestion `HTTP 503`). `calc` = double certification multi-architecture `< 2 Ko` (`exit 3` sur divergence) ; `list` = répartition multi-jalons ou double certif ; `range`/`stride` & `stream` = file dynamique *pull-queue* (local démarre à `t = 0`, Colab rejoint dès prêt, zéro attente bloquante) + réduction 3-hash N-voies (`24 o`/worker). Rejet statique `exit 2` WAN `.fibc > 256 Mio` sans `--allow-wan-export`. | Modèle `09` (`09` § 4, § 5) |
| **`GM-COLAB-12`** | **Budgets `--max-cu` recalibrés sur tarifs réels, coupe-circuit interne & `NoColabTPU`** : défauts `[plafonds durs]` recalibrés sur `A100 = 13,10 CU/h` et `L4 ≈ 3,09 CU/h` (`[MESURÉ]`) : `cpu K=1` **`0,05 [0,50]`**, `cpu K=2..3` **`0,15 [0,50]`**, `t4` **`0,25 [1,00]`**, `l4` **`0,30 [1,50]`**, `a100`/`g4` **`0,75 [2,50]`**, `h100` **`1,50 [4,00]`**, `hybrid` **`def_gpu + def_cpu(K) [min(5,00, hard_gpu + hard_cpu)]`**. Double garde : pré-vol `cu_balance >= max_cu && est_cu <= max_cu` (`exit 4`) **+** coupe-circuit chronomètre mur interne (`elapsed * max(cu_rate, profile_rate) / 3600 >= max_cu → ClusterGuard.Close() + exit 5`, palliant la latence du grand livre `colab usage`). | `876e576` + `09` (`09` § 1, § 5) |

#### Audit algorithmes `FibCPU` & `PoC-8` ([Dossier 08](dossiers/08-audit-algorithmes-fibcpu.md))

| ID | Décision normative tranchée (`REPRENDRE` / `ADAPTER` / `ÉCARTER`) | Source PoC |
|---|---|---|
| **`GM-FIBCPU-01`** | **Fast Doubling Takahashi & interdiction du `1-mul` final (`A1`)** : **REPRENDRE** `advanceUint64Prefix` (`<= 92` intérieur / `<= 93` final sans `F(94)` `u64`), `takahashiCombine` 1-passe fusionnée (`3,25×` moins trafic DDR5) et `addTwoInPlace`/`subTwoInPlace` $O(1)$. **ÉCARTER** le raccourci `i == 0` à 1 produit sur tout chemin certifié : omet `F(n-1)` (casse `PROOF_ITEM` v3 & Cassini) et ralentit `F(1M)` de `+10,9 %` sous `a² ‖ c²`. | Audit `A1` + PoC-8B Exp 3 (`08` § 1.1, § 2.5) |
| **`GM-FIBCPU-02`** | **Symétrie `isFibSymMatrix` & `TransformCache` `REV-14` (`A2`/`A4`)** : **ÉCARTER** `MatrixExponentiationCalculator` et Strassen-Winograd (`1,94×–3,35×` plus lents). **ADAPTER** `isFibSymMatrix` (`3` produits $p_1=a_1 a_2, p_2=b_1 b_2, p_3=d_1 d_2$) + **`TransformCache` LRU à clé 64 bits `REV-14` (séparation de domaine, `0` alloc clé, cap `<= 512 Mio`)** dans `engines/common/transform_cache.hpp` pour **`stride` $Q^\Delta$** (`+22,53 %`–`+24,88 %`), et `localFFTCache` intra-pas pour `Tripling`/`Quintupling` (`T05`, `T11`). | Audit `A2`/`A4` + PoC-8A/8B Exp 4 (`08` § 1.2, § 2.6) |
| **`GM-FIBCPU-03`** | **Chaîne CPU C++20 `0-dep` & seuil `--engine auto = 100M` (`A3`)** : **ÉCARTER** délégation boîte noire `FibCPU` (oracle seul), portage `bigfft` Fermat (`74`/`147 Gio` OOM), `FFTBasedCalculator` (`1,02×–4,48×` pire) et `-tags gmp`. **ADAPTER** `engines/common/mul_sub.hpp` : **`Schoolbook → Karatsuba (32/48 limbes) → Toom-3 (384/512 limbes, +7,6–9,3 %) → NTT 4-step 3×64b (8 192 limbes = 512 Kbits en 24T ; 32 768 en 1T)`** ; relever `--engine auto` (`calc`/`list`) à **`N >= 100M`** (`>= 10M` sur `stream`). | PoC-8A + PoC-8B Exp 1/1b/3 (`08` § 2.2–2.5) |
| **`GM-FIBCPU-04`** | **Parallélisme hybride `8P+16E` `parallelSteal` & fenêtrage `a² ‖ c²` (`A4`)** : **ADAPTER** le vol de travail atomique lock-free `parallelSteal` dans `engines/common/parallel_steal.hpp` (`+16,28 %`–`+32,33 %` ABBA, `+20,99 %` à `F(100M)`). Borner `a² ‖ c²` à **`[512 limbes (32 Kbits), 8 192 limbes (512 Kbits))`** sur `> 16` cœurs (évite `2,21×` de régression à `100K`) et l'interdire en NTT `> 4M` bits. | Audit `A4`/`A5` + PoC-8B Exp 2/3 (`08` § 1.4, § 2.4–2.5) |
| **`GM-FIBCPU-05`** | **Mémoire `BumpAllocator`/Arène, `FormatScientific`, `"FIBC"` v1 & `list.go` (`A5`)** : **REPRENDRE** `"FIBC"` v1 (`StreamWriter` 0-alloc, `validateTopLimb`, `assertEOF`), `opportunisticAddMaxDelta = 64` et `FormatScientific` Go (encadrement 128/384b dans `internal/fibc`/`oracle`). **ADAPTER** `BumpAllocator` (`save`/`restore`) + `CalculationArena` `2,66×` en C++20 (`engines/common/bump_arena.hpp`). **ÉCARTER** `GCController`, `largeWordPools` (`4 Gio`) et `ComputeRange` 1T. | Audit `A5` (`08` § 1.5, § 3) |
| **`GM-FIBCPU-06`** | **Calibration ABBA dans `fibcpugpu bench` sans nouvelle commande (`A5`)** : **ADAPTER** le protocole entrelacé **ABBA (`3` tours, score `stability × decisiveness`)** et les options **`--calibrate [--profile PATH]`** dans `internal/bench` (`T13`, profil JSON atomique versionné à signature matérielle, TTL `7` jours). **Zéro 9e sous-commande noyau** : grammaire `8` commandes (`+ colab` `J5`) et DAG Go **`10/11`** (`11/12` `J5`) strictement intacts. | Audit `A5` + `GM-SYS-04`/`09` (`08` § 1.5, § 4) |

*Synthèse `REPRENDRE / ADAPTER / ÉCARTER` (`FibCPU/` → `FibCPUGPU/`)* : **REPRENDRE** (`advanceUint64Prefix` `<= 92/93`, `takahashiCombine` 1-passe + `±2` $O(1)$, `"FIBC"` v1, `delta = 64`, `FormatScientific` Go) · **ADAPTER** (`SB→KA→Toom-3→NTT 3×64b`, `parallelSteal` `8P+16E`, fenêtrage `a² ‖ c²` `[512, 8 192)`, `isFibSymMatrix` + `TransformCache REV-14` `<= 512 Mio`, `localFFTCache` DAG, `BumpAllocator`/arène C++20, calibration ABBA `--calibrate` dans `bench`) · **ÉCARTER** (délégation boîte noire `FibCPU`, raccourci `1-mul` final, `bigfft` anneaux de Fermat, `MatrixExp`/Strassen, `FFTBasedCalculator`, `-tags gmp`, `GCController`, `largeWordPools` `4 Gio`, `ComputeRange` mono-thread).

---

## 3. Domaine mathématique et spécification normative des moteurs

### 3.1 Dimensionnement exact et récurrences vérifiées (`[VÉRIFIÉ]`)

| Palier | $N$ | `bitlen` exact | Limbes `uint64` ($L$) | Charge utile $8L$ | Trame `"FIBC"` v1 (`24 + 8L`) | Taille SI / IEC |
|---|---:|---:|---:|---:|---:|---:|
| **`1B`** | `1 000 000 000` | `694 241 913` | `10 847 530` | `86 780 240 o` | `86 780 264 o` | `0,0868 Go` / `0,0808 Gio` |
| **`10B`** | `10 000 000 000` | `6 942 419 136` | `108 475 299` | `867 802 392 o` | `867 802 416 o` | `0,8678 Go` / `0,8082 Gio` |
| **`50B`** | `50 000 000 000` | `34 712 095 681` | **`542 376 496`** (`2^{29}+1{,}025\,\%`) | `4 339 011 968 o` | `4 339 011 992 o` | `4,3390 Go` / `4,0410 Gio` |
| **`100B`** | `100 000 000 000` | `69 424 191 362` | **`1 084 752 991`** | `8 678 023 928 o` | `8 678 023 952 o` | `8,6780 Go` / `8,0820 Gio` |
| **Somme (`4` trames)** | — | — | **`1 746 452 316`** | `13 971 618 528 o` | **`13 971 618 624 o`** | **`13,9716 Go` / `13,0121 Gio`** |

**Récurrences canoniques** sur l'état $(F(k), L(k))$ avec $\varepsilon = (-1)^k$ et $F(k-1) = (L(k) - F(k))/2$ (`[VÉRIFIÉ]` sur $k \in \{0..500\}$) :
1. **Initialisation `smallPair` / `advanceUint64Prefix` (`<= 92` intérieur / `<= 93` final, `GM-EXACT-07`, `GM-FIBCPU-01`)** : évalue en `uint64` sans allocation les bits de poids fort tant que l'indice reste `<= 92` en boucle (conservant $F(k+1) \le F(93) = 12\,200\,160\,415\,121\,876\,738 < 2^{64}$) ou `<= 93` au dernier bit (**interdiction** de calculer $F(94) > 2^{64}-1$ en `uint64`), puis forme $L(n) = F(n) + 2 F(n-1)$ en multi-précision (`2` limbes pour $n \in \{92, 93\}$).
2. **Doubling `DOUBLE(2k)` (2 carrés *in-place* + fusion 1-passe, `GM-FIBCPU-01`)** : $S_a = F(k)^2$, $S_c = F(k-1)^2$, combinés en **une passe unique** (`takahashiCombine`, `3,25×` moins de trafic DDR5) avec ajustement `±2` en $O(1)$ amorti : $F(2k-1) = S_a + S_c$, $F(2k+1) = 4 S_a - S_c + 2\varepsilon$, $F(2k) = 3 S_a - 2 S_c + 2\varepsilon$, $L(2k) = 5 S_a + 2\varepsilon$ (et `DOUBLE_ADD1(2k+1)` : $(F(2k+1), L(2k+1) = 2 F(2k) + F(2k+1))$). **Interdiction normative du raccourci final `i == 0` à 1 produit** ($F(2k) = a(a+2c)$ / $F(2k+1) = (2a-c)(2a+c)+2\varepsilon$) sur tout chemin certifié : il omet $F(n-1)$ (exigé par `PROOF_ITEM` v3 et Cassini) et ralentit `F(1M)` de `+10,9 %` sous `a² ‖ c²` (`[MESURÉ PoC]` `08` § 2.5).
3. **Tripling `TRIPLE(3k)` (`-20,8 %`)** : $S = F(k)^2$, $P_3 = 5 S + 3\varepsilon$, $F(3k) = F(k)\cdot P_3$, $L(3k) = L(k)\cdot P_3 - 2\varepsilon L(k)$ ($\widehat{P_3}$ 100 % partagé).
4. **Quintupling `QUINTUPLE(5k, Phi)` (`P_hi`-partagé, `-13,7 %` vs Takahashi)** : $S = F(k)^2$, $Q = S^2$, $P_F = 25 Q + 25\varepsilon S + 5$, $P_L = P_F - 10\varepsilon S - 4$. Avec $M = 2 L_k + 1$ et $B_M = 2^{64 M}$, $P_F = P_{\text{lo},F} + B_M P_{\text{hi}}$ partage intégralement $P_{\text{hi}}$ avec $P_L$ à un emprunt/retenue scalaire $b \in \{0, 1\}$ près (`9` transformées de taille $\approx 3 L_k$ au lieu de `6` de taille $5 L_k$ ; ramène `10B → 50B` à $N = 5\cdot 2^{26}$, `2,50 Gio`/tampon).
5. **Récupération de $F(n-1)$ et identité de Cassini** : $F(n-1) = (L(n) - F(n)) \gg 1$ ; Cassini $F(n-1)^2 + F(n)F(n-1) - F(n)^2 = (-1)^n$.

### 3.2 Planificateur `Milestone DAG` (`C4`, `GM-EXACT-07`, `GM-EXACT-08`)

Implémenté en Go stdlib `0-dep` dans `internal/dag` (validé par PoC-4 sur `5/5` suites contre `math/big` + Cassini) :
1. **Déduplication, tri & `OrderMap`** : construit `UniqueSorted` et `OrderMap[j] = idx(Requested[j])`.
2. **Univers candidat & DP papillons** : génère les préfixes binaires $\lfloor n/2^d \rfloor$ et les relais `5`-lisses $s\cdot 2^a 3^b 5^c$ entre cibles $s \mid t$, puis sélectionne le coût minimal en papillons $N\log_2 N$ sur les longueurs $\{2^a, 3\cdot 2^a, 5\cdot 2^a\}$ parmi `SMALL(<=93)`, `DOUBLE`, `DOUBLE_ADD1`, `ADD_DELTA(<=64)`, `TRIPLE` et `QUINTUPLE(Phi)` (`MinMultBase = 32`).
3. **Ordonnancement *liveness*** : chaque nœud porte un `refCnt` égal à son degré sortant plus `1` s'il est cible ; libération immédiate dès `refCnt == 0` (`assert len(live) == 0` en sortie). Sur `{1B, 10B, 50B, 100B}`, le plan exact produit **`29` nœuds**, **`MaxLiveNodes = 2`**, **`11,090G` éléments NTT** et **`322,623G` papillons** (`-35,83 %` éléments / `-35,10 %` papillons vs `17,281G` / `497,08G` pour 4 Takahashi indépendants `[VÉRIFIÉ]`).
4. **Restitution d'ordre & doublons (`GM-EXACT-08`)** :
   - `--format none\|sci` : méta-données $O(1)$ conservées en mémoire, restituées dans l'ordre exact `Requested[0..m-1]` sans recalcul de doublons.
   - `--format bin -o PATH` (seekable) : précalcul exact des offsets cumulés `off[j]` par Binet 120 décimales, `pwrite` dans `<dir>/.fibcpugpu-<pid>-<rand>.tmp` (`O(1)` RAM additionnel) + duplication vers les slots doublons.
   - `--format bin` sur `stdout` (pipe non seekable) : streaming direct si `Requested` monotone non décroissant ; si non monotone, tamponnage RAM autorisé jusqu'à **`256 Mio`**, sinon rejet pré-vol **`exit 2`** (orienter vers `-o PATH`).

### 3.3 Moteur hybride exact `C3` (`fibcpugpu-cuda`, `cuda-3p64`)

#### Triplet NTT 64 bits, constantes Montgomery/Garner et non-débordement (`[VÉRIFIÉ]`)

| Premier | Forme | Décimal & Hexadécimal | $(v_2, v_3, v_5)$ | $g_j$ | $\omega_{5\cdot 2^{28}}$ | Réduction `sm_120` (`GM-EXACT-01`) | Débit ILP `[MESURÉ PoC]` |
|---|---|---|---|---:|---|---|---:|
| **$p_1$** | $2^{64}-2^{32}+1$ | `18446744069414584321` (`0xffffffff00000001`) | `(32,1,1)` | `7` | `0x4718f81fd3970aa1` | **Goldilocks PTX** | **`345,25 G-mulmod/s`** |
| **$p_2$** | $2^{64}-2^{40}+1$ | `18446742974197923841` (`0xffffff0000000001`) | `(40,2,1)` | `19` | `0x17a66d3caf283805` | **Montgomery `c_128`-safe** (`P2_NINV = 0xfffffeffffffffff`) | **`289,49 G-mulmod/s`** |
| **$p_3$** | $2^{64}-241\cdot 2^{32}+1$ | `18446743038622433281` (`0xffffff0f00000001`) | `(32,1,1)` | `7` | `0x5dfa3c139cdb30c5` | **Montgomery `c_128`-safe** (`P3_NINV = 0xffffff0effffffff`) | **`291,61 G-mulmod/s`** |

- **Constantes Garner 192 bits** (`[VÉRIFIÉ]`) : $p_1^{-1}\bmod p_2 = \texttt{0xfffffefffefeff01}$, $p_1^{-1}\bmod p_3 = \texttt{0x0ffffff0eeeeeef0}$, $p_2^{-1}\bmod p_3 = \texttt{0x0000000011111101}$, $(p_1 p_2)^{-1}\bmod p_3 = \texttt{0x0fedcb9a99abcde0}$.
- **Borne de non-débordement CRT** : $M = p_1 p_2 p_3 \approx 2^{192{,}00}$. Sous $c_i < N(2^{64}-1)^2$, la marge vaut **`34,68` bits** à $5\cdot 2^{27}$, **`33,68` bits** à $5\cdot 2^{28}$ (`34,68` bits sous $L \le N/2$), **`32,42` bits** à $3\cdot 2^{30}$ (`250B`, où $2L(125\text{B}) = 2\,711\,882\,476 > 5\cdot 2^{29}$ de `+1,025 %`), **`31,42` bits** à $3\cdot 2^{31}$ (`500B`) et **`28,09` bits** (`29,09` bits sous $L \le N/2$) à $15\cdot 2^{32}$.
- **Noyaux 4-step *in-place*** (`GM-EXACT-02`–`04`) : Winograd-5 (`5` mulmods), twiddles pré-convertis `×R` (`0` conversion de domaine sur `d_buf`, empreinte exacte **`81 960 o` / `80,04 Kio`** : `16 384 o` `__constant__` + `40 o` `c_r5` + `<= 65 536 o` `d_tw_m`), roundtrip fusionné `1024` (`8,25 Kio` smem), et sentinelle obligatoire **`k_check_tail_zero`** sur `[2L..N-1]` (`0,78–3,40 ms` `[MESURÉ PoC]`, `flag != 0 → exit 3`). Parité bit-à-bit vérifiée **`0` écart vs GMP `mpn_sqr`** jusqu'à `10,49M` limbes saturés `0xffffffffffffffff`.

#### Sélection VRAM 6 sous-paliers (`GM-EXACT-05` + `GM-COLAB-09`) & politique RAM adaptative 3 paliers (validée PoC-2)

Le balayage `sm_120` mesuré jusqu'à `5·2^28` (`10,00 Gio`) établit un débit soutenu de **`159,4–162,2 G-papillons/s`** (`160,9 G-papillons/s` à `10,00 Gio` `[MESURÉ PoC]`, `1,81×` l'ancrage initial), déplaçant le seuil PCIe à **$B^* = 43{,}5\text{ Go/s} > 28{,}65\text{ Go/s}$** et propulsant **`C(ii-b)` Karatsuba double-tamponné** en tête en local `16 Gio` (`5,09 s` vs `5,78 s`, `-12,0 %`). Sur GPU haute VRAM (`J5` Colab `L4`/`A100`/`H100`, [Dossier 09](dossiers/09-colab-gpu-et-orchestration-4-piliers.md)), le nouveau palier **`C(0)` Full-VRAM** supprime tout transfert PCIe inter-étapes (`S_a`, `c`, résidus `R_1, R_2`, tampon NTT, Garner 192b, retenue 2 passes et fusion Takahashi 100 % en HBM).

- **Aiguillage VRAM unifié (`GM-EXACT-05` local `J2`–`J4` étendu aux 6 sous-paliers `GM-COLAB-09` en `J5`, sur `V_budget = min(0,92·free, free - 1 Gio)` à `100B`)** :
  1. `V_budget >= 40,0 Gio` *(Colab `A100 80G` / `H100 80G`, `V_budget ≈ 72,8 Gio`)* → **`C(0-direct)` Full-VRAM** (`38,89 Gio` à `100B`, `19,74 Gio` à `50B`, `0` PCIe inter-étapes ; `50B→100B` = `~2,86 s` `A100 80G` / `~1,59 s` `H100 80G`, DAG = `~5,56 s` / `~3,09 s` `[PROJETÉ]`) ;
  2. `35,0 Gio <= V_budget < 40,0 Gio` *(Colab `A100 40G`, `V_budget ≈ 36,4 Gio`)* → **`C(0-kara)` Full-VRAM Karatsuba** (`33,89 Gio` à `100B`, `+2,5 Gio` marge, `0` PCIe ; `50B→100B` = `~4,12 s`, DAG = `~6,82 s` `[PROJETÉ]`) ;
  3. `15,5 Gio <= V_budget < 35,0 Gio` *(Colab `L4 22,5 Gio`, `V_budget ≈ 20,7 Gio`)* → **`C(i)+`** (`14,64 Gio` 1-buf + `d_in` à `100B`, `~8,87 s` / `~15,3 s` DAG `[PROJETÉ]` ; à `N <= 50B`, les seuils `C(0-direct)`/`C(0-kara)` s'abaissent dynamiquement à `20,5` / `18,0 Gio`, plaçant `L4` en **`C(0-direct)`** `19,74 Gio` dès `50B`) ;
  4. `12,5 Gio <= V_budget < 15,5 Gio` *(Local `RTX 5080 Laptop` `13,51 Gio` et Colab `T4` `~13,5 Gio`)* → **`C(ii-b)`** Karatsuba $5\cdot 2^{27}$ (`12,0 Gio` 2-buf + `d_in` ; local `50B→100B` = **`5,09 s`**, DAG = **`8,53 s`** `[PROJETÉ]`) ;
  5. `10,8 Gio <= V_budget < 12,5 Gio` → **`C(i)`** Direct $5\cdot 2^{28}$ (`10,4 Gio` 1-buf ; local `50B→100B` = **`5,78 s`**, DAG = **`9,22 s`** `[PROJETÉ]`) ;
  6. `V_budget < 10,8 Gio` ou dépassement in-VRAM → **`C(iii)` Bailey 4-step hors-VRAM** (`<= 2,2 Gio` VRAM ; local `50B→100B` = **`13,00 s`**, `250B` `~30,9 s` + `51 Gio` spill). *(Extension `250B`/`500B` `[VÉRIFIÉ/PROJETÉ]` : `L(125B) = 1 355 941 238` exige `N = 3·2^{30}` (`24,00 Gio`) ; `A100/H100 80G` exécutent `250B` `100 %` in-VRAM en `C(i)-2buf` (`58,7 Gio`, `~8,26 s` / `~4,76 s` sans Bailey), et **`A100/H100 80G`** exécutent `500B` (`3·2^{31}`) en `C(i)` `48,6 Gio` VRAM + `142 Gio` RAM (`< 167 Gio` RAM mesurés).)*
- **Aiguillage RAM hôte (`GM-SYS-02` / `GM-EXACT-06`, sur `MemAvailable`, `--spill auto|off|on`)** :
  1. `MemAvailable >= 33 Gio` *(Windows `63,4 Gio` ou `.wslconfig memory=52GB`)* → **`memory_mode = "ram"`** : pic **`28,80 Gio`** (troncature `2L` + Garner *in-place* sur $p_3$ + fusion Takahashi), `+0,00 s` ;
  2. `23 Gio <= MemAvailable < 33 Gio` *(WSL2 défaut `31,03 Gio`, `MemAvailable ~29,4 Gio`)* → **`memory_mode = "spill-odirect"`** : éviction asynchrone `O_DIRECT` (`64 Mio`/bloc, pré-allocation normative `posix_fallocate`, `Δ Cached = +0,0 Mio` `[MESURÉ PoC]`, écriture `5,24 Go/s` pré-alloué / `3,39 Go/s` neuf et lecture `5,49 Go/s` concurrentes GPU+CPU) de `c` (`4,04 Gio`) et `S_a` (`8,08 Gio`) sur `--spill-dir` (non-`FAT32`, `>= 16 Gio` libres), ramenant le pic à **`20,72 Gio`** pour un surcoût recalibré sous `C(ii-b)` (`5,09 s`, `~0,85 s`/premier) de **`+2,41 s`** pré-alloué (`7,50 s` `50B→100B`, **`10,94 s` DAG**) ou **`+3,74 s`** sur fichier neuf (`8,83 s` / `12,27 s`, contre `+2,31 s` sur la base pré-PoC-3 `1,37 s`/premier de PoC-2) — **zéro `.wslconfig` obligatoire** ;
  3. `MemAvailable < 23 Gio` *(ou `< 1,15 × peak_needed(N)`)* → refus pré-vol **`exit 4`** avant toute allocation.
- **Pipeline vertical 3 étages et interdiction de $a^2 \parallel c^2$** : Étage 1 `CUDA Stream Compute` ($p_{j+1}$) $\parallel$ Étage 2 `CUDA Stream DMA` ($p_j$, `28,65 Go/s` agrégés sous `asyncEngineCount = 1`, overlap `85,5 %`) $\parallel$ Étage 3 `24 cœurs CPU` (Garner 192b BMI2/ADX + retenues 2 passes `~0,97 s` + fusion Takahashi + `SHA-NI` + `O_DIRECT`). La co-exécution horizontale $a^2$ (GPU) $\parallel$ $c^2$ (CPU) est **normativement interdite** au-delà de `500M` (ralentit dès $\rho = T_C/T_G > 2/\alpha \approx 1{,}74$, jusqu'à `4,0×–5,8×` à `10B..100B` `[VÉRIFIÉ/PROJETÉ]`).

### 3.4 Moteur CPU natif unifié C++20 (`fibcpugpu-cpu`, `C2` & `C5` Modes 1–2, `GM-FIBCPU-01`–`06`)

Tranché irrévocablement par PoC-1 (`GM-SYS-01`), confirmé sur 6 VMs Colab (`GM-COLAB-02`) et calibré par `PoC-8` (`08` § 2) : **100 % C++20** (`-std=c++20 -O3 -march=haswell -mavx2 -mbmi2 -madx -pthread`, zéro `-msha` statique, zéro `-mavx512*`, `SHA-NI` sous garde CPUID dynamique `__builtin_cpu_supports("sha")`), partageant intégralement `engines/common/*.hpp` avec `fibcpugpu-cuda` (`0` FFI, `37,6 Ko` en PoC-1).
- **Chaîne de multiplication adaptative `0-dep` (`mul_sub.hpp`, `GM-FIBCPU-03`)** : **`Schoolbook` → `Karatsuba`** à **`32` limbes (`mul`) / `48` limbes (`sqr`)** → **`Toom-3` (Bodrato–Zanoni)** à **`384` limbes (`mul`) / `512` limbes (`sqr`)** (`+9,3 %` à `F(1M)` et `+7,6 %` à `F(10M)` `[MESURÉ PoC]`, battant déjà `FibCPU` à `100K` `0,096` vs `0,248 ms` et `1M` `2,339` vs `3,408 ms`) → **`NTT 4-step 3×64 bits`** à **`8 192` limbes (`512 Kbits`)** en `24` threads (`8 192–9 216` pour `mul` ; **`32 768` limbes** en mono-thread), avec `BumpAllocator` scopé (`save`/`restore`) + `CalculationArena` `2,66×` (`bump_arena.hpp`, `0` `malloc` en boucle).
- **Parallélisme hybride `8P+16E` & seuil `--engine auto` (`GM-FIBCPU-03`, `GM-FIBCPU-04`)** : toutes les boucles parallèles (`NTT`, `Garner`, `carry`, `L1-Tiled`) utilisent le vol de travail atomique lock-free **`parallelSteal`** (`parallel_steal.hpp`, gain mesuré **`+16,28 %` à `+32,33 %`** en ABBA, `+20,99 %` à `F(100M)` `[MESURÉ PoC]`). Le parallélisme externe `a² ‖ c²` est borné à **`[512 limbes (32 Kbits), 8 192 limbes (512 Kbits))`** sur `> 16` cœurs (évite `2,21×` de régression mesurée à `100K` sous `128` limbes) et interdit en NTT `> 4M` bits. Compte tenu du coût d'initialisation CUDA en WSL2 (`150–255 ms` mur `[MESURÉ]`), `--engine auto` route `calc`/`list` sur `fibcpugpu-cpu` jusqu'à **`N < 100M`** et bascule sur `fibcpugpu-cuda` dès **`N >= 100M`** (`>= 10M` inchangé sur `stream` ; seuils affinables via `fibcpugpu bench --calibrate`).
- **Mode exact `C2` (`0` GPU)** : NTT 4-step séquentielle 3×64 bits base $2^{64}$ en DDR5 (pic `28,80 Gio` à `100B`), encadrée en § 3.6 entre cible AVX2/radix-4-8 (`~82,5 s`), radix-4/Montgomery scalaire (`~160–220 s`) et borne brute scalaire `PoC-7`/`PoC-8B` (`~376 s` `[PROJETÉ]`).
- **Mode 1 `range [A..B]` (`L1-Tiled Limb-Stripe`)** : tranches de `S = 1 024` limbes (`16 Kio`/paire, optimal sur E-cores `32 Kio` L1d et Colab `EPYC` `32 Kio`), blocs de `K = 256` termes (`uint8_t carries[256]`, réduction DDR5 `192×`), **ordonnancement dynamique `parallelSteal` par blocs pondérés P/E** (`4 024–4 036 t/s` à `1B`, `1 051 Go/s` effectifs `[MESURÉ]`), partitionnement en $P$ tuiles dès $W > W_{\min}(P)$ (`~1 350` termes à `1B`), anneau ordonné `2P` slots alignés `4 Kio`.
- **Mode 2 `stride` (`A..B --step Δ`, `GM-STREAM-03`, `GM-FIBCPU-02`)** : validé `100 %` bit-à-bit par PoC-6 sur `0..100 000` (`Δ ∈ {1..1000}` + cas limites). Aiguillage normatif : `[1, 12]` → `L1-Tiled` ; `[13, 92]` → $Q^\Delta$ 1-limbe **fusionné 1-passe** (`1,514 ms/chk` sur `1M` limbes) ; `>= 93` et $L_\Delta < 0{,}5 L_B^{0{,}8}$ ($M \ge 4P$) → **`isFibSymMatrix` (`3` produits asymétriques NTT) + `TransformCache REV-14`** (`transform_cache.hpp`, clé 64b `splitmix64` à séparation de domaine, `0` alloc clé, cap `<= 512 Mio`, gain **`+22,53 %` à `+24,88 %`** mesuré sur `10` sauts `[MESURÉ PoC]`) ; sinon Fast Doubling // / `Milestone DAG` (avec `localFFTCache` intra-pas pour `Tripling`/`Quintupling`).
- **Briques `FibCPU` explicitement écartées (`GM-FIBCPU-01`–`05`)** : délégation boîte noire à `FibCPU` (interdite hors oracle `verify --parity`/`tests/` : `+12,6 ms` processus, pas de `F(n-1)` pour `PROOF_ITEM` v3), portage `bigfft` anneaux de Fermat (`74`/`147 Gio` OOM à `50B`/`100B`), `MatrixExp`/Strassen (`1,94×–3,35×` plus lents `[MESURÉ]`), `FFTBasedCalculator` (`1,02×–4,48×` plus lent `[MESURÉ]`), `-tags gmp` (`ncw/gmp` viole `ZeroThirdPartyDeps`/CGO), `GCController`/`largeWordPools` (`4 Gio`), et `ComputeRange` mono-thread. Côté Go (`internal/fibc`/`oracle`), `FormatScientific` par encadrement 128/384 bits (zéro `float64`) est repris en stdlib `0-dep`.

### 3.5 Moteur streaming `C5` Mode 3 (`0..100B` en $O(1)$) et digest parallèle canonique

1. **`sci-stream` décimal-prêt (`GM-STREAM-01`, `GM-STREAM-02`)** : préfixe exact `u256` pour `0 <= n <= 250` ; pour `n > 250`, ancrage `BigFloat<4>` (256 bits, `>= 225` bits exacts à `100B`) + table `INV_POW10_2J` (`40 × 512` bits) tous les **`L_anchor = 65 536`** termes, puis récurrence mise à l'échelle décimale sans division matérielle (multiplication magique `0xcccccccccccccccdULL` sur les `20,9 %` de rollovers) :
   - `P <= 18` → **`Q64.64` (`u128`)**, `E_BOUND = 2^{22}` (`42` bits de garde fractionnaires) ;
   - `19 <= P <= 34` → **`Q116.76` (`u192`)**, `E_BOUND = 2^{24}` (`52` bits de garde fractionnaires) ;
   - Si $|\text{frac}(y_k) - 0{,}5| \le E_{\text{BOUND}}$, repli déterministe **`tiebreak_bf512(k, P)`** (`BigFloat<8>`, `512` bits). Certifié **`0` divergence** sur `200 004` chaînes `FibCPU` + `14 240` chaînes Binet 250 chiffres + `205/205` déclenchements forcés `BF512` (`[VÉRIFIÉ]` PoC-5).
2. **`mod-stream`** (`2^64`, `10^9+7`, `2^61-1`, `crt2x32`, `P` personnalisé) : `BlockAdd` en calcul pur / `--format digest` (`36,43 ms` brut, `411,83 ms` 3-hash à `100B`) ; **`Warp-Coalesced Matrix Leapfrog Q^32`** (`828,3 Go/s` GDDR7, `0 o` smem) pour l'écriture VRAM/DMA `mod`, et **`BlockAdd + smem 32×33`** (`822,2 Go/s`) pour `sci-stream`.
3. **Digest parallèle canonique (`GM-STREAM-07`)** : avec `splitmix64` (constantes Steele–Lea–Flood `0x9e3779b97f4a7c15`, `0xbf58476d1ce4e5b9`, `0x94d049bb133111eb`), projection `val_k` (`F(k) mod M`, ou `q_k ^ (e10_k * C)` pour `P <= 18`, ou `splitmix64(q_hi) ^ q_lo ^ (e10_k * C)` pour `P >= 19`) et triplet commutatif/associatif :
   $$\texttt{xor64} = \bigoplus_{k=A}^{B} \text{val}_k, \qquad \texttt{sum64} = \left(\sum_{k=A}^{B} \text{val}_k\right) \bmod 2^{64}, \qquad \texttt{indexed\_mix\_xor64} = \bigoplus_{k=A}^{B} \text{splitmix64}\bigl(k \oplus \text{splitmix64}(\text{val}_k)\bigr)$$
   Prouvé invariant en 7-voies (`CPU 1..24T ≡ GPU BlockAdd/Leapfrog`) et sensible aux permutations (`swap(F(1000), F(1001))` bascule `37/64` bits `[VÉRIFIÉ]`).

### 3.6 Tableau de référence strict (4 piliers : local `0 CU` et Google Colab CPU + GPU opt-in `J5`)

| Scénario / moteur | `1B` | `10B` | `50B` | `100B` | Pic RAM / VRAM | Statut épistémique |
|---|---:|---:|---:|---:|---|---|
| **Pilier 2 Local `C3` `cuda-3p64` (`C(ii-b)`) isolé** *(calcul+PCIe, `"ram"`)* | `0,04 s`\* | `0,52 s` | `3,29 s` | **`8,38 s`** (`50B→100B`: `5,09 s`) | `28,80 Gio` / `12,0 Gio` | **`[PROJETÉ]`** (ancré PoC-3 `160,9 Gb/s` + PCIe `28,65 Go/s`) |
| **Pilier 2 Local `C3+C4` DAG `{1B,10B,50B,100B}` (`"ram"` / `"spill-odirect"`)** | `0,04 s` | `0,52 s` | `3,44 s` | **`8,53 s`** / **`10,94 s`** (`posix_fallocate`, `~11–17 s` wall) | **`28,80` / `20,72 Gio`** / `12,0 Gio` | **`[PROJETÉ]`** (PoC-2 `+2,41 s` recalibré `C(ii-b)` + PoC-3 + PoC-4) |
| **Pilier 2 Local `C3` `C(iii)` Bailey hors-VRAM** (`50B→100B` / isolé) | — | — | — | `13,00 s` pas (`~16,3 s` isolé) | `30,7 Gio` / **`<= 2,2 Gio`** | **`[PROJETÉ]`** (ancré PoC-3 + PCIe `28,65 Go/s`) |
| **Pilier 1 Local `C2` `fibcpugpu-cpu` 24T** (`0` GPU, repli `>= 100M` si pas de CUDA)\*\* | `~0,6 s` (`1,5–1,8 s` scal. / `3,24 s` brut) | `~7,4 s` (`16–20 s` / `~36 s`) | `~40,1 s` (`85–110 s` / `~185 s`) | `~82,5 s` (`160–220 s` / `~376 s`) | `28,80 Gio` / `0` | `1B` brut **`[MESURÉ PoC]`** · autres **`[PROJETÉ]`** (cible AVX2 / rad-4 Mont / brut `PoC-7`/`PoC-8B`) |
| **Pilier 1 Local `C5` Mode 1 `range [A..B]` (`L1-Tiled` 24T, `none/sci`)** | **`4 024 t/s`** | `240–280` (12T) / `402 t/s` (24T) | `13–20 t/s` (4T) | `5–7 t/s` (2T) | `4,2`–`34,7 Go` / `0` | `1B` **`[MESURÉ]`** · `10B..100B` **`[PROJETÉ]`** |
| **Pilier 2 Local `C5` Mode 3 `stream` GPU `mod 2^64` (brut / digest 3-hash)** | `0,41` / `3,79 ms` | `3,51` / `39,1 ms` | `18,1` / `204,4 ms` | **`36,43`** / **`411,83 ms`** | `< 64 Mio` / `< 64 Mio` | **`[MESURÉ]`** / **`[MESURÉ PoC]`** |
| **Pilier 2 Local `C5` Mode 3 `stream` GPU `sci` (`P=7` / `P=34` + 3-hash)** | `15,7` / `24,9 ms` | `176` / `309 ms` | `870 ms` / `1,56 s` | **`1,80 s`** / **`3,10 s`** | `< 64 Mio` / `< 64 Mio` | **`[MESURÉ PoC]`** (`BF512_hits = 0`) |
| **Pilier 1 Local `C5` Mode 3 `stream` CPU 24T (`mod 2^64` / `sci P=34`)** | `9,96 ms` / `418 ms` | `35,0 ms` / `~4,2 s` | `~155 ms` / `~20,9 s` | **`310,3 ms`** / `~41,8 s` | `< 64 Mio` / `0` | `1B`, `10B mod`, `100B mod` **`[MESURÉ PoC]`** · autres **`[PROJETÉ]`** |
| **Pilier 3 Colab CPU `J5` `--high-mem` (`1` VM `EPYC` 8T, `0,26 CU/h`) — `P1` `C2`** | `1,8 s` (`0,0010 CU`) | `21,7 s` (`0,0025 CU`) | `117,4 s` (`0,0094 CU`) | **`241,6 s`** (`4,03 min`, `0,0184 CU`, +`12,7 s` setup) | `28,80` / `49,7 Gio` | **`[PROJETÉ]`** (calibré PoC-7 `0,434 G-bfly/s`, ratio `2,93×` CPU) |
| **Pilier 3 Colab CPU `J5` — `range` `L1-Tiled` (`1` VM / `K=3`, `0,26–0,78 CU/h`)** | **`674,8`** / **`+2 024 t/s`** | `67,5` / `+202,4 t/s` | — | `3,39` / **`+10,18 t/s`** | `49,7 Gio` / VM (`K <= 3`) | `1` VM `1B` **`[MESURÉ PoC]`** · autres **`[PROJETÉ]`** |
| **Pilier 3 Colab CPU `J5` — `stream` `mod 2^64` (`1` VM AVX2 / `K=3` + `12,7 s`)** | **`10,49 ms`** (`95,4 G/s`) | **`129,1 ms`** (`77,4 G/s`) | `~646 ms` (`1` VM) | `14,0 s` (`1` VM) / `13,1 s` (`K=3`) | `< 64 Mio` / VM (`K <= 3`) | `1B`/`10B` **`[MESURÉ PoC]`** · `50B`/`100B` **`[PROJETÉ]`** |
| **Pilier 4 Colab GPU `T4` (`--high-mem`, `sm_75`, `15 Gio`, `~1,07–1,71 CU/h`)** | — | `3,22 s` (`FibGPU` `[MESURÉ]`) | — | **`~26,7 s`** DAG (`C(ii-b)` `~16,0 s` pas) · `stream`: `1,26 s` `mod` / `9,48 s` `P=34`\*\*\* | `28,8 Gio` (`51 Gio`) / `12,0 Gio` | `10B` `FibGPU` **`[MESURÉ]`** · `100B` **`[PROJETÉ]`** |
| **Pilier 4 Colab GPU `L4` (`sm_89`, `22,5 Gio`, `52 Gio` auto, `~3,09 CU/h`)** | — | `1,92 s` (`FibGPU` `[MESURÉ]`) | `C(0)` `19,74 Gio` | **`~15,3 s`** DAG (`C(i)+` `~8,87 s` pas) · `stream`: `674 ms` `mod` / `5,08 s` `P=34`\*\*\* | `28,8 Gio` (`52 Gio`) / `14,64 Gio` | `10B` `FibGPU` **`[MESURÉ]`** · `100B` **`[PROJETÉ]`** |
| **Pilier 4 Colab GPU `A100 40G / 80G` (`sm_80`, `13,10 CU/h` `[MESURÉ]`)** | — | `0,94 s` (`FibGPU` `[MESURÉ]`) | `C(0)` `19,74 Gio` | **`~6,82 s`** (`C(0-kara)`) / **`~5,56 s`** (`C(0-direct)` `~2,86 s` pas) · `stream`: `462 ms` `mod` / `3,49 s` `P=34`\*\*\* | `83,5–167 Gio` / `33,89`–`38,89 Gio` | `10B` `FibGPU` **`[MESURÉ]`** · `100B` **`[PROJETÉ]`** |
| **Pilier 4 Colab GPU `H100 80G` (`sm_90`, `~18,05+ CU/h`, dispo variable)** | — | — | `C(0)` `19,74 Gio` | **`~3,09 s`** DAG (`C(0-direct)` `~1,59 s` pas) · `stream`: `269–351 ms` `mod` / `2,03–2,65 s` `P=34`\*\*\* | `167 Gio` / `38,89 Gio` | **`[PROJETÉ]`** (`HTTP 503` backend possible `[MESURÉ]`) |

*\*`0,04 s` = calcul GPU pur extrapolé PoC-3 ; en mur avec initialisation de contexte CUDA WSL2 (`150–255 ms` `[MESURÉ]` `PoC-8A`), compter `~0,20–0,31 s` (d'où la bascule `--engine auto` à `N >= 100M`).*
*\*\*Sur `Local C2`, la première valeur indique la cible optimisée AVX2/radix-4-8, la seconde la fourchette radix-4/Montgomery scalaire (`0-dep`), et la troisième la borne brute scalaire `PoC-7`/`PoC-8B` (cohérente à `±1 %` avec la borne brute `1 107,7 s` Colab divisée par le ratio CPU mesuré `2,93×`). Sur l'hôte RTX 5080, `C3` CUDA prend le relais dès `100M` (`8,38 s` à `100B`).*
*\*\*\*Hors temps de provisionnement VM Colab GPU (`T_setup ≈ 15–45 s`, fatbinary précompilé par défaut économisant `~50,2 s` vs `--remote-build` `[MESURÉ 876e576]`).*

### 3.7 Orchestration 4 piliers (`--target hybrid`, `J5` opt-in, [Dossier 09](dossiers/09-colab-gpu-et-orchestration-4-piliers.md))

Le mode `--target hybrid` coordonne jusqu'à **4 piliers simultanés** (Pilier 1 CPU local + Pilier 2 GPU local + Pilier 3 `0..3` VMs Colab CPU + Pilier 4 `0..1` VM Colab GPU, plafond dur plateforme `1` GPU Colab actif `[MESURÉ]`) selon une analyse honnête des murs physiques (`WAN 2,42 Mo/s up / 4,16 Mo/s down`, `T_setup` `12,7 s` CPU / `25–45 s` GPU) :

1. **`P1` (`calc`, `list`)** :
   - **Jalon unique `F(100B)` ou DAG `{1B,10B,50B,100B}`** : le local (`8,53 s` / `10,94 s` spill) termine avant le boot VM Colab GPU ; découper un pas `50B→100B` sur WAN enverrait `4,34 Go` (`29,9 min`) et télécharger `13,97 Go` `.fibc` coûte `56,0 min` (`+7,60 CU` d'attente WAN sur `A100` pour `8,68 Go`). En conséquence, **`calc --target hybrid`** réalise une **double certification croisée multi-architecture** parallèle (`RTX 5080 sm_120` × `Colab GPU/CPU`, échange `1 063 o` IPC v3, `exit 3` sur divergence SHA-256).
   - **Lots de $M$ jalons `100B` indépendants (`--format none|sci`, `< 2 Ko`/jalon)** : gain temps-mur net dès **`M >= 6`** (`RTX 5080` + `A100 80G` : `41,9 s` vs `50,3 s` **`-16,7 %`** ; `M = 10` : `57,2 s` **`-31,7 %`** ; `M = 20` : `90,6 s` **`-45,9 %`** `[PROJETÉ]`), et déblocage complet sur poste sans GPU local ou pour `250B`/`500B` (`A100/H100 80G` sans Bailey).
2. **`P2a` (`range [100B..100B+W]`, `stride 100B`, `--format none|sci|digest`)** :
   - **Découverte physique `[VÉRIFIÉ]`** : une paire roulante $(F_{100\text{B}-1}, F_{100\text{B}})$ pèse **`2 × 8,082 = 16,164 Gio > 15,92 Gio` (`RTX 5080`)** et `> 15,0 Gio` (`T4`), interdisant le `range` en VRAM locale (seul le CPU local opère à `~6,0 t/s`). **`L4` (`22,5 Gio`)** loge `1` tuile (`~9,6 t/s`) et **`A100/H100 80G`** logent jusqu'à `4` tuiles roulantes (`64,65 Gio` HBM, `~40–65 t/s` `[PROJETÉ]`). En sharding 4 piliers (`Local CPU + Colab GPU + 3×Colab CPU` pré-amorcées), **`range [100B..100B+W]`** accélère dès `W >= 240` (`W = 500` : **`1,87×–1,91×`**, ou **`1,83×–1,91×`** en froid `Local CPU + A100/H100` ; `W = 1 000` : **`3,11×–3,29×`**, ou **`2,95×–3,29×`** en froid) et **`stride 100B`** atteint **`1,63×–1,76×`** à `M = 10` et **`2,74×–3,48×`** à `M = 100` (`[PROJETÉ]`).
3. **`P2b` (`stream`, `--format digest` seul)** :
   - **File dynamique *pull-queue / work-stealing* & invariance 3-hash N-voies (`[VÉRIFIÉ]`)** : les piliers locaux tirent des tranches dès `t = 0` (multiples de `L_anchor = 65 536` en `sci-stream`) ; Colab CPU (`~12,7 s`) et Colab GPU (`~25–45 s`) rejoignent la file dès prêts (zéro attente bloquante, zéro *tail-stall*). Les monoïdes abéliens $(\mathbb{Z}/2^{64}\mathbb{Z}, \oplus)$ et $(\mathbb{Z}/2^{64}\mathbb{Z}, +)$ sur indice global `k` garantissent une **invariance bit-à-bit N-voies** (payload WAN `24 o`/worker).
   - **Honnêteté temps-mur** : sur un seul `stream 0..100B`, la RTX 5080 (`0,41 s` `mod` / `3,10 s` `P=34`) finit `8×–85×` avant le boot Colab. Le gain mur net `>= 20 %` s'ouvre sur hôte sans GPU local dès **`N >= 110B`** (`sci P=34`, plancher `84B`), ou avec RTX 5080 sur balayages massifs **`>= 1,83T–2,13T`** (`sci P=34`) / **`>= 13,2T–15,3T`** (`mod` 3-hash) `[PROJETÉ]`.

---

## 4. Formats binaires canoniques (`"FIBC"`, `"FIBS"`, `"FIBM"`) et protocole IPC JSONL (`protocol_version = 3`)

### 4.1 Formats binaires octet par octet (strictement little-endian, zéro `__attribute__((packed))`)

1. **`"FIBC"` v1 (`calc`/`list`/`range`/`stride --format bin`, `GM-STREAM-04`)** — strictement identique au monorepo (concaténable sans séparateur) :

| Offset | Taille | Type | Champ | Invariant normatif |
|---:|---:|---|---|---|
| `0..3` | `4 o` | ASCII | `magic` | `"FIBC"` (`46 49 42 43`) |
| `4..7` | `4 o` | `uint32` LE | `version` | `1` (sinon `exit 3`) |
| `8..15` | `8 o` | `uint64` LE | `n` | Indice $n$ |
| `16..23` | `8 o` | `uint64` LE | `bitlen` | `bitlen == 0 ⇔ n == 0` |
| `24..24+8L-1` | `8L o` | `uint64[L]` LE | `limbs` | `L = 0` si `bitlen == 0`, sinon `(bitlen - 1)/64 + 1` ; `limbs[L-1] != 0` et `64*(L-1) + bitlen64(limbs[L-1]) == bitlen` |

2. **`"FIBS"` v1 (`stream --format sci-bin`, `GM-STREAM-05`)** — en-tête fixe `32 o` + blocs de 64 termes (`delta_exp10_mask u64` + mantisses décimales déjà arrondies `u64`/`u128`, `0` double arrondi TMD) + pied `SHA-256` `32 o` :

| Offset | Taille | Type | Champ | Valeur / invariant normatif |
|---:|---:|---|---|---|
| `0..3` | `4 o` | ASCII | `magic` | `"FIBS"` (`46 49 42 53`) |
| `4..5` | `2 o` | `uint16` LE | `version` | `1` |
| `6` | `1 o` | `uint8` | `precision` | $P \in [1, 34]$ |
| `7` | `1 o` | `uint8` | `flags` | bit `0`: `mantissa_u128` (`P >= 19`) ; bit `1`: `has_sha256_footer` (`1`) ; bit `2`: `block64_delta_exp10` (`1`) ; bits `3..7`: `0` (`exit 3` sinon) |
| `8..15` | `8 o` | `uint64` LE | `start` | Indice $A$ |
| `16..23` | `8 o` | `uint64` LE | `end` | Indice $B$ (`start <= end`, `count = end - start + 1`) |
| `24` | `1 o` | `uint8` | `mantissa_bytes` | `8` (`P <= 18`) ou `16` (`19 <= P <= 34`, cohérent avec `flags & 1`) |
| `25` | `1 o` | `uint8` | `block_terms` | `64` (fixe en v1) |
| `26..31` | `6 o` | `uint48` LE | `start_exp10` | Exposant décimal de $F(\text{start})$ (`0` si `start == 0`) |
| `32..T-33` | variable | blocs `64` | `blocks` | Pour chaque bloc de $t = \min(64, \text{reste})$ termes : `delta_exp10_mask` (`8 o` LE, bit $j = e_{10}(k) - e_{10}(k-1) \in \{0, 1\}$, bit `0` bloc `0` = `0`, bits $j \ge t$ = `0`) + `t × mantissa_bytes` (`q_k` décimal arrondi) |
| `T-32..T-1` | `32 o` | octets | `sha256_footer` | `SHA-256` couvrant `[0 .. T-33]` ; taille exacte $T = 64 + 8\lceil\text{count}/64\rceil + \text{count}\cdot\text{mantissa\_bytes}$ |

3. **`"FIBM"` v1 (`stream --format mod`, `GM-STREAM-06`)** — en-tête fixe `32 o` + résidus LE contigus + pied `SHA-256` `32 o` :

| Offset | Taille | Type | Champ | Valeur / invariant normatif |
|---:|---:|---|---|---|
| `0..3` | `4 o` | ASCII | `magic` | `"FIBM"` (`46 49 42 4D`) |
| `4..5` | `2 o` | `uint16` LE | `version` | `1` |
| `6` | `1 o` | `uint8` | `word_bytes` | `4` (`uint32` si $M \le 2^{32}$ hors CRT) ou `8` (`uint64`) |
| `7` | `1 o` | `uint8` | `modulus_id` | `0` = custom, `1` = `2^64`, `2` = `10^9+7`, `3` = `2^61-1`, `4` = `crt2x32` |
| `8..15` | `8 o` | `uint64` LE | `start` | Indice $A$ |
| `16..23` | `8 o` | `uint64` LE | `end` | Indice $B$ (`start <= end`, `count = end - start + 1`) |
| `24..31` | `8 o` | `uint64` LE | `modulus_value` | `0` (`id=1`), `1000000007` (`id=2`), `2305843009213693951` (`id=3`), `4294967327063015425` (`id=4`, `0x3b9aca073b800001`), ou $M \ge 2$ (`id=0`) |
| `32..T-33` | `count·w` | LE contigu | `residues` | Pour `crt2x32` : `((uint64)(F(k) mod 10^9+7) << 32) | (F(k) mod 998244353)` |
| `T-32..T-1` | `32 o` | octets | `sha256_footer` | `SHA-256` couvrant `[0 .. 32 + count·word_bytes - 1]` ; taille exacte $T = 64 + \text{count}\cdot\text{word\_bytes}$ |

**Écriture atomique & `O_DIRECT` (`GM-EXACT-11`, `GM-STREAM-09`)** : tout fichier `-o` est écrit dans `<dir>/.fibcpugpu-<pid>-<rand>.tmp` (`0600 O_CREAT | O_EXCL | O_WRONLY | O_DIRECT`, repli sans `O_DIRECT` si `EINVAL`), complété à `4 Kio` sur le dernier bloc puis ramené à la taille exacte par `ftruncate(fd, exact_bytes)`, `fsync(fd)`, et exposé par **`os.Rename` + `fsync(parent_dir)` uniquement après validation de tous les `PROOF_ITEM` (`DONE`)**. En cas d'erreur, signal ou `exit 3`, le `.tmp` est supprimé (`0` octet partiel visible).

### 4.2 Protocole IPC JSONL *commit-then-challenge* `protocol_version = 3` (`< 2 Ko`/jalon, `GM-EXACT-09`)

Transport : lignes JSON compactes UTF-8 terminées par `\n` (`LF`) sur `stdin`/`stdout`, strictement **`<= 2 048` octets/ligne** (`stdout` réservé au JSONL, diagnostics sur `stderr`). Les entiers 64 bits pouvant excéder $2^{53}$ (`primes`, `fn_mod_p`, `fnm1_mod_p`) sont encodés en chaînes décimales ASCII `^[0-9]+$`.

```mermaid
stateDiagram-v2
    [*] --> WAIT_INIT : Orchestrateur Go lance worker
    WAIT_INIT --> ITEM_LOOP : Worker -> INIT (<= 2 048 o)
    ITEM_LOOP --> WAIT_CHALLENGE : Worker -> COMMIT_ITEM (idx, n, bitlen, sha256, sci, step_op)
    WAIT_CHALLENGE --> WAIT_PROOF : Go valide Binet + top_limb -> CHALLENGE_ITEM (8 premiers)
    WAIT_PROOF --> ITEM_LOOP : Worker -> PROOF_ITEM (16 résidus, cassini/step/tail_zero) [idx < m-1]
    WAIT_PROOF --> WAIT_DONE : Go valide 16 résidus + Cassini [idx == m-1]
    WAIT_DONE --> ATOMIC_COMMIT : Worker -> DONE (items_verified == m)
    ATOMIC_COMMIT --> [*] : rename(.tmp -> dest) + fsync(dir) -> exit 0
```

**Messages normatifs et tailles mesurées PoC-4 (`1 063 o`/jalon `< 2 048 o`)** :
1. **`INIT`** (worker → Go, `151 o`) :
   `{"type":"INIT","protocol_version":3,"engine":"cuda-3p64","mode":"dag-list","item_count":4,"targets":[1000000000,10000000000,50000000000,100000000000]}`
2. **`COMMIT_ITEM`** (worker → Go, `298 o` à `P=34`, émis **avant** lecture de `CHALLENGE_ITEM`, après contrôle `top_limb != 0` et `64*(L-1)+bitlen(top_limb) == predicted_bitlen`) :
   `{"type":"COMMIT_ITEM","protocol_version":3,"item_index":3,"n":100000000000,"bitlen":69424191362,"num_limbs":1084752991,"step_op":"DOUBLE(2k)","sha256":"<64 hex>","sci":"<O(1)>","compute_ms":5086.120}`
3. **`CHALLENGE_ITEM`** (Go → worker, `249 o`) :
   `{"type":"CHALLENGE_ITEM","protocol_version":3,"item_index":3,"primes":["5764607523034235009","6123456789012345773","6891234567890123467","7234567890123456823","7789012345678901279","8123456789012345743","8567890123456789067","9123456789012345697"]}` — 8 premiers distincts tirés uniformément par **échantillonnage par rejet** (`crypto/rand`, `ProbablyPrime(0)`) dans $[2^{62}, 2^{63})$ hors des `39` `FORBIDDEN_PRIMES` (les 8 entiers ci-dessus sont réels et vérifiés premiers) ; re-validés côté worker par **Miller–Rabin déterministe 7 bases** (`{2, 325, 9375, 28178, 450775, 9780504, 1795265022}`, Sinclair 2011 ; rejet `exit 2` si composé/invalide).
4. **`PROOF_ITEM`** (worker → Go, `516 o`) :
   `{"type":"PROOF_ITEM","protocol_version":3,"item_index":3,"fn_mod_p":["r0","r1","r2","r3","r4","r5","r6","r7"],"fnm1_mod_p":["q0","q1","q2","q3","q4","q5","q6","q7"],"cassini_ok":true,"step_check_ok":true,"tail_zero_ok":true,"verify_ms":142.350}` — **règle de non-tautologie** : les 16 résidus (chaînes décimales `^[0-9]+$` dans `[0, p_i - 1]`) sont réduits par Horner `uint128` / réduction GPU depuis les **mêmes tampons de limbes** hachés dans `sha256`, jamais par récurrence modulaire séparée. `step_check_ok` vérifie l'identité du dernier pas (`DOUBLE`/`DOUBLE_ADD1`/`TRIPLE`/`QUINTUPLE`/`ADD_DELTA`) mod $p_{\text{int}} = 2^{61}-1$ ; `tail_zero_ok` certifie `0` bit non nul sur `[2L..N-1]`.
5. **`DONE`** (worker → Go, `111 o`) :
   `{"type":"DONE","protocol_version":3,"items_verified":4,"total_compute_ms":8530.120,"total_verify_ms":221.456}`

**Validation souveraine Go** : recalcul indépendant de `(F(n) mod p_i, F(n-1) mod p_i)` via `FastDoublingModPairUint64` (`0` allocation, `< 10 µs`). Probabilité qu'une erreur quelconque échappe aux 8 défis indépendants : $P_{\text{miss}} \le 1{,}60 \times 10^{-72}$ par jalon (`calc` utilise `item_count = 1`, `item_index = 0`). Toute violation de schéma, ligne `> 2 048 o` ou discordance entraîne la suppression de `.tmp` et **`exit 3`**.

### 4.3 Table normative et vérifiée des `39` `FORBIDDEN_PRIMES` (`GM-EXACT-10`, `[VÉRIFIÉ]`)

Déduplication exacte : $p_1$ figure déjà à l'indice `[0]` des 36 premiers de `FibGPU` ; l'ajout de $p_2$ `[36]`, $p_3$ `[37]` et $10^9+7$ `[38]` produit exactement **`39` nombres premiers strictement distincts**, tous vérifiés par `ProbablyPrime(0)` :

| Indices | Valeurs décimales exactes | Rôle interne exclu du tirage `CHALLENGE` |
|---:|---|---|
| `[0]` | `18446744069414584321` | $p_1 = 2^{64}-2^{32}+1$ Goldilocks (`FibGPU` + `FibCPUGPU`) |
| `[1]` | `18446744056529682433` | $P_2^{\text{old}} = 2^{64}-2^{34}+1$ (`FibGPU`) |
| `[2]` | `2305843009213693951` | $p_{\text{int}} = 2^{61}-1$ (`step_check_ok` + `mod-stream`) |
| `[3..13]` | `6597069766657`, `39582418599937`, `46179488366593`, `50577534877697`, `79164837199873`, `96757023244289`, `171523813933057`, `215504279044097`, `217703302299649`, `255086697644033`, `263882790666241` | FLINT `fft_small` (`1`–`11` sur `33`) |
| `[14..24]` | `310062279032833`, `321057395310593`, `340848604610561`, `409018325532673`, `420013441810433`, `435406604599297`, `448600744132609`, `474989023199233`, `505775348776961`, `560750930165761`, `600333348765697` | FLINT `fft_small` (`12`–`22` sur `33`) |
| `[25..35]` | `659706976665601`, `699289395265537`, `815837627809793`, `837827860365313`, `864216139431937`, `868614185943041`, `910395627798529`, `1013749720809473`, `1022545813831681`, `1086317488242689`, `1108307720798209` | FLINT `fft_small` (`23`–`33` sur `33`) |
| `[36]` | `18446742974197923841` | $p_2 = 2^{64}-2^{40}+1$ Solinas/Montgomery (`FibCPUGPU`) |
| `[37]` | `18446743038622433281` | $p_3 = 2^{64}-241\cdot 2^{32}+1$ Montgomery (`FibCPUGPU`) |
| `[38]` | `1000000007` | $p_{\text{stream}} = 10^9+7$ (`FibCPUGPU` `C5` `mod-stream`) |

---

## 5. Contrat complet de la CLI `fibcpugpu` et *Feature Map* (`FM-01`..`FM-32`, `IA-R2`)

### 5.1 Grammaire, validation et exclusions mutuelles (`GM-SYS-04`, `GM-COLAB-07`)

Analyse manuelle stricte (zéro `flag` stdlib). Pré-règles : `--help`/`-h` en premier argument ou après sous-commande valide avant `--` → usage sur `stdout` (`exit 0`) ; `--version`/`-V` seul (arité `1`) → `fibcpugpu <version> (<commit>)\n` (`exit 0`) ; tout premier argument inconnu suivi de `--help` → `exit 2`. Tout indice respecte **`^[0-9]+([KMB])?$`** (majuscules strictes `K=10^3, M=10^6, B=10^9`, sans débordement `uint64` ; rejet `exit 2` sur `1b`, `+5`, `-1`, `1_000`, `1e9`, `""`, `> 2^64-1`).

```text
usage: fibcpugpu calc [OPTIONS] N
       fibcpugpu list [OPTIONS] <n1,n2,... | --stdin>
       fibcpugpu range [OPTIONS] A..B
       fibcpugpu stride [OPTIONS] A..B --step DELTA
       fibcpugpu stream [OPTIONS] A..B
       fibcpugpu verify [OPTIONS] <file.fibc|.fibc.zst|.fibs|.fibm>
       fibcpugpu bench [OPTIONS] N [N...]
       fibcpugpu doctor [OPTIONS]
       fibcpugpu colab <doctor|status|usage|stop-all> [OPTIONS]   # Jalon opt-in J5 uniquement
       fibcpugpu --help | -h | --version | -V
```

| Sous-commande | Options normatives & défauts | Exclusions mutuelles & rejets statiques (`exit 2`) |
|---|---|---|
| **`calc`** | `--engine <auto\|cuda\|cpu>` (`auto`), `--threads N` (`0`), `--format <none\|bin\|sci>` (`none`), `--precision P` (`1..34`, `7`), `-o`/`--output PATH`, `--zstd`, `--spill <auto\|off\|on>` (`auto`), `--spill-dir DIR`, `--no-fibcpu`, `--timeout DUR` (`15m`), `--json`, `-q` | `--json` interdit avec `--format bin\|sci` sans `-o` ; `--zstd` exige `--format bin` ou `-o` ; `--precision` interdit avec `--format bin` sans `--json` ; `--spill-dir` interdit avec `--spill off` ; arité `!= 1` |
| **`list`** | Idem + `--stdin` (1 indice/ligne) + `--preserve-order` (`true` défaut) | Positionnel `n1,n2,...` exclusif avec `--stdin` ; éléments vides (`1,,2`) interdits ; pipe `stdout` non-monotone `> 256 Mio` en `--format bin` → `exit 2` |
| **`range`** | Idem + `--tile-s N` (`1024`), `--tile-k N` (`256`), `--force-large` (lève uniquement le cap `10 Go`, jamais la garde disque) | `A > B` ; `--tile-s < 64` ou non multiple de 64 ; `--tile-k < 2` ou impair ; mêmes exclusions `--json`/`--zstd` |
| **`stride`** | Idem `range` + **`--step DELTA`** (obligatoire, `>= 1`, accepte `K/M/B`) | `--step` absent ou `DELTA == 0` ; mêmes exclusions que `range` |
| **`stream`** | `--engine`, `--threads`, `--format <digest\|sci\|sci-bin\|mod>` (`digest`), `--precision P` (`1..34`, `7`), `--modulus <2^64\|10^9+7\|2^61-1\|crt2x32\|P>` (`2^64`), `-o`, `--zstd`, `--timeout DUR` (`30m`), `--json`, `-q` | `--modulus` interdit si `--format != mod\|digest` ; `--precision` interdit si `--format == mod` ; `--json` interdit avec `sci\|sci-bin\|mod` sans `-o` ; **`--zstd` interdit si `--format` ∈ `{digest, sci-bin, mod}`** (`GM-STREAM-10`) |
| **`verify`** | `--parity` (recoupement SHA-256 `FibCPU`, `N <= 10^8`), `--precision P` (`7`), `--fibcpu-bin PATH`, `--no-fibcpu`, `--json`, `-q` | `--parity` exclusif avec `--no-fibcpu` et interdit sur `.fibs`/`.fibm` ; arité `!= 1` |
| **`bench`** | `--engine`, `--threads`, `--spill`, `--warmup N` (`1`), `--runs N` (`5`), `--out PATH`, `--calibrate` (ABBA 3 tours, `GM-FIBCPU-06`), `--profile PATH` (profil JSON atomique TTL `7` j), `--timeout DUR`, `--json`, `-q` | `-o`, `--zstd`, `--format` interdits ; `--runs < 1` ou `--warmup < 0` ; `--profile` exige `--calibrate` ; arité `< 1` (sauf `--calibrate` seul) |
| **`doctor`** | `--json`, `-q` | Tout argument positionnel → `exit 2` |

**Options opt-in Google Colab CPU + GPU & mode `hybrid` 4 piliers (`J5`, `GM-COLAB-07`, `GM-COLAB-09`–`12`)** : sur `J0`–`J4`, `--target colab` et `--target hybrid` sont rejetés en `exit 2`. En `J5`, `--target <local|colab|hybrid>` (défaut inviolable `local`, `0 CU`) expose :
- Sous `--target colab` *(distant pur)* : `--accelerator <cpu|t4|l4|a100|h100|g4|auto>` (liste blanche normalisée `lower → UPPER` avant `colab new --gpu`, bloquant tout fallback silencieux vers `A100` ; `auto` conservateur : `cpu` `< 100M` ou `--engine cpu`, `l4` `100M..100B`, `a100` `> 100B`, jamais `g4`/`h100`), `--workers <1..3>` (uniquement si `--accelerator cpu` ; `> 1` avec GPU → `exit 2`).
- Sous `--target hybrid` *(orchestration 4 piliers : Local CPU + Local GPU + Colab CPU + Colab GPU)* : `--colab-gpu <none|t4|l4|a100|h100|g4>` (défaut `none`, `<= 1` VM GPU active) et `--colab-cpu-workers <0..3>` (défaut `0` si `--colab-gpu != none`, sinon `1`). Exige au moins un pilier Colab actif (`--colab-cpu-workers > 0 || --colab-gpu != none`), et interdit `--accelerator` / `--workers` (`exit 2`).
- Drapeaux Colab transversaux (`J5`) : `--high-mem` (requis sur `cpu` et `t4` si `N > 10B` → sinon `exit 4` ; activé sur `a100` ; ignoré avec warning `stderr` sur `l4`/`g4`/`h100`), `--remote-build` (opt-in explicite + repli automatique pour Colab GPU ; interdit sur CPU seul ou `local` → `exit 2`), `--max-cu <float>` (défauts `[plafonds durs]` : `cpu K=1` `0,05 [0,50]`, `cpu K=2..3` `0,15 [0,50]`, `t4` `0,25 [1,00]`, `l4` `0,30 [1,50]`, `a100`/`g4` `0,75 [2,50]`, `h100` `1,50 [4,00]`, `hybrid` `def_gpu+def_cpu(K) [min(5,00, hard_gpu+hard_cpu)]` ; `<= 0` ou `> hard_cap` → `exit 2`), `--keep` (`1` seule VM Colab totale uniquement ; interdit si `> 1` VM Colab ou `--target local` → `exit 2`), `--colab-config PATH` (`wsl.exe -e wslpath -u`, placé **avant** la sous-commande `colab`), `--allow-wan-export` (requis pour `calc`/`list` `--format bin > 256 Mio`).
- **Rejets statiques `exit 2` (avant tout appel réseau / `0 CU`)** : tout TPU (`tpu*`, `v2`, `v3`, `v5e*`, `v6e*` → `NoColabTPU`) ; tout drapeau Colab combiné à `--target local` ; `--target hybrid` sans pilier Colab actif ou mixé avec `--accelerator`/`--workers` ; `--target colab` avec `--colab-gpu`/`--colab-cpu-workers` ou GPU + `--workers > 1` ; `--target colab|hybrid` sur `range`/`stride --format bin`, `stream --format sci|sci-bin|mod`, `verify`, `doctor`, `bench --calibrate`/`--profile`, `bench --target hybrid`, `calc --workers > 1`, et `calc`/`list --format bin > 256 Mio` sans `--allow-wan-export`. Sous-commandes `0 CU` `J5` : `fibcpugpu colab doctor|status|usage` et `fibcpugpu colab stop-all --yes`.

### 5.2 Schémas `--json` canoniques (`schema_version = 1`, `GM-SYS-05`)

Toute sortie `--json` est un unique objet JSON UTF-8 sans BOM terminé par `\n` (`SetEscapeHTML(false)`). Les exemples ci-dessous portent les valeurs recalibrées PoC-2..PoC-8 (`"colab"` omis sous `--target local` ; le profil JSON atomique `--calibrate` suit `GM-FIBCPU-06` avec `schema_version = 1`, signature matérielle et TTL `7` jours) :

- **`calc`** : `{"schema_version":1,"command":"calc","n":100000000000,"engine":"cuda-3p64","memory_mode":"ram","bitlen":69424191362,"num_limbs":1084752991,"sha256":"<64 hex>","sci":"4.450291e+20898764024","verified":true,"challenge_primes_count":8,"cassini_ok":true,"step_check_ok":true,"tail_zero_ok":true,"fibcpu_cross_check":null,"output_path":"","compute_ms":8380.0,"verify_ms":142.4,"wall_ms":10250.0}`
- **`list`** : `{"schema_version":1,"command":"list","engine":"cuda-3p64","memory_mode":"spill-odirect","format":"bin","count":4,"dag_nodes":29,"dag_savings_pct":35.83,"items":[{"n":1000000000,"bitlen":694241913,"num_limbs":10847530,"sha256":"<64 hex>","sci":"7.952318e+208987639","verified":true}],"total_bytes":13971618624,"output_path":"milestones.fibc","compute_ms":10940.0,"verify_ms":221.5,"wall_ms":15300.0}`
- **`range` / `stride`** : `{"schema_version":1,"command":"range","engine":"cpu-l1tiled","memory_mode":"ram","start":100000000,"end":100000200,"step":1,"format":"none","count":201,"last_bitlen":69424330,"last_sci":"2.971946e+20898805","total_bits":13954276286,"output_path":"","compute_ms":42.1,"wall_ms":49.3}`
- **`stream`** : `{"schema_version":1,"command":"stream","engine":"cuda-stream","start":0,"end":100000000,"format":"digest","modulus":"2^64","precision":null,"count":100000001,"digest":{"xor64":"5e63c8710f048701","sum64":"ac5626fcced45757","indexed_mix_xor64":"bcd2c465d15cc36b"},"fallback_bf512_count":0,"output_path":"","compute_ms":0.42,"wall_ms":84.6}`
- **`verify`** : `{"schema_version":1,"command":"verify","file":"milestones.fibc","format":"FIBC-v1","frame_count":4,"verified":true,"challenge_primes_count":8,"fibcpu_cross_check":null,"parity_ok":null,"items":[{"n":1000000000,"bitlen":694241913,"sha256":"<64 hex>","sci":"7.952318e+208987639"}],"verify_ms":168.5}`
- **`bench`** : `{"schema_version":1,"command":"bench","engine":"cuda-3p64","memory_mode":"ram","warmup":1,"runs":5,"results":[{"n":1000000000,"verified":true,"compute_ms":{"min":40.2,"median":41.5,"p95":43.1,"max":43.5},"wall_ms":{"min":118.0,"median":122.4,"p95":127.0,"max":128.2}}]}`
- **`doctor`** : `{"schema_version":1,"command":"doctor","ok":true,"host":{"os":"linux","cpu_cores":24,"mem_total_bytes":33322635264,"mem_available_bytes":31600054272,"gpu_name":"NVIDIA GeForce RTX 5080 Laptop GPU","vram_free_bytes":15775825920,"nvme_free_bytes":553600000000,"memory_mode_100b":"spill-odirect","wslconfig_recommended":true},"checks":[{"id":"worker_cpu","ok":true,"detail":"build/fibcpugpu-cpu"},{"id":"worker_cuda","ok":true,"detail":"build/fibcpugpu-cuda (sm_120)"},{"id":"ram_100b","ok":true,"detail":"29.43 GiB avail -> spill-odirect (peak 20.72 GiB)"},{"id":"spill_dir","ok":true,"detail":"/tmp (ext4, non-FAT32)"},{"id":"zero_cu","ok":true,"detail":"local only (0 CU)"}]}`
- **Bloc `"colab"` opt-in (`J5`, `omitempty` sous `--target local`)** : `{"colab":{"target":"hybrid","pillars_active":["local_cpu","local_gpu","colab_cpu","colab_gpu"],"colab_gpu":"a100","colab_cpu_workers":2,"high_mem":true,"remote_build":false,"vram_tier_remote":"C(0-direct)","cu_before":3790.34,"cu_after":3790.21,"cu_delta":0.13,"sessions_leaked":0}}` (sous `--target colab`, `"accelerator"` remplace `"colab_gpu"`/`"colab_cpu_workers"`, et `"shards"` est inclus `omitempty` sur `range`/`stride`/`stream`).
*(Note de lecture : dans les exemples `list` et `verify` ci-dessus, le tableau `items` est abrégé au premier jalon par concision ; en exécution réelle, `len(items) == count` ou `frame_count`.)*

### 5.3 Codes de sortie `{0, 2, 3, 4, 5}`, gardes pré-vol et `EPIPE`/`2>&-`

| Code | Signification normative | Jetons `stderr` (`fibcpugpu: ...`) & gardes |
|---:|---|---|
| **`0`** | Succès complet | `stderr` vide hors progression (`-q` silencieux) ; `2>&-` toléré sans erreur (`GM-SYS-07`) |
| **`2`** | Erreur d'usage, syntaxe `N`, exclusions mutuelles, fichier absent (`verify`), pipe non-monotone `> 256 Mio`, `zstd` interdit, combinaisons Colab illégales | `stdout` strictement vide ; `fibcpugpu: invalid ...` |
| **`3`** | Échec d'exactitude ou d'intégrité (`SHA-256`, `CHALLENGE`, `Cassini`, `step_check_ok`, `tail_zero_ok`, `top_limb`, format `"FIBC"`/`"FIBS"`/`"FIBM"`, `--parity`) | Purge `.tmp` immédiate ; `fibcpugpu: verification failed: ...` |
| **`4`** | Garde pré-vol ou infra : worker absent, RAM `< 23 Gio`, VRAM, mur $\Theta(N^2)$ (`D_req > 10 Go` sans `--force-large` ou `D_req > F_free - max(10 %·F_free, 4 Gio)`), rejet `G:`/`FAT32`, `EPIPE`, pré-vol `--high-mem` (`cpu`/`t4` `N > 10B`) ou budget `--max-cu` / `HTTP 503` GPU (`J5`) | `max_supported_n=`, `requested_bytes=`, `free_bytes=`, `mem_available_bytes=`, `required_bytes=`, `disk_required_bytes=`, `disk_free_bytes=` |
| **`5`** | `--timeout` dépassé, `SIGINT`/`SIGTERM`, ou coupe-circuit chronomètre mur `--max-cu` (`J5`) | Annulation worker + purge `.tmp`/`spill` (+ `ClusterGuard.Close()` sous `WithoutCancel(30s)` en `J5`) |

### 5.4 Carte des fonctionnalités (*Feature Map*, `contracts/feature_map.md`, `IA-R2`)

Chaque parcours `FM-01`..`FM-32` s'exécute sur le **binaire compilé réel** `build/fibcpugpu(.exe)` (jamais `go run`) via le skill persistant `.agents/skills/fibcpugpu-verify/SKILL.md` :

| ID | Parcours utilisateur réel sur binaire compilé | Coût | Observable vérifié (`IA-R1`, `IA-R2`) | Jalon |
|---|---|---:|---|---|
| **`FM-01`** | `fibcpugpu --help`, `fibcpugpu calc --help`, `fibcpugpu --version` | `0 CU` | `stdout` LF sans CR, `exit 0` | `J0` |
| **`FM-02`** | Rejets syntaxe `N` (`1b`, `+5`, `-1`, `1_000`, `1e9`, `""`, overflow `u64`, `unknown --help`) | `0 CU` | `stdout` vide, `stderr` `fibcpugpu: ...`, `exit 2` | `J0` |
| **`FM-03`** | Sonde `stderr` fermé (`fibcpugpu --version 2>&-`) et `EPIPE` sur pipe tronqué (`head -c 64`) | `0 CU` | `2>&- → exit 0` ; `EPIPE → exit 4`, `0` `.tmp` résiduel | `J0` |
| **`FM-04`** | `fibcpugpu doctor --json` (Windows & WSL2) | `0 CU` | `schema_version=1`, `ok=true`, `memory_mode_100b`, `zero_cu` | `J0` |
| **`FM-05`** | `fibcpugpu verify` sur 6 vecteurs dorés `contracts/fib_*.fibc`, `.fibc.zst`, corruption 1-bit, troncature, absent | `0 CU` | `exit 0` valide, `exit 3` corrompu/tronqué, `exit 2` absent | `J0` |
| **`FM-06`** | Garde pré-vol $\Theta(N^2)$ : `fibcpugpu range 0..1B --format bin -o tmp.fibc` (sans `--force-large`) et cible `G:`/`FAT32` | `0 CU` | Rejet immédiat `< 50 ms`, `disk_required_bytes=`, `exit 4`, `0` fichier créé | `J0` |
| **`FM-07`** | `fibcpugpu calc 0`, `1`, `2`, `93`, `94`, `1000`, `1M --format bin --json -o tmp.fibc` (CPU) | `0 CU` | Parité SHA-256 `FibCPU`, `F(93)`/`F(94)` exacts, `verified=true` | `J1` |
| **`FM-08`** | `fibcpugpu range 1M..1M+2000 --format bin -o tmp.fibc` & `--format sci` (CPU `L1-Tiled`) | `0 CU` | Parité octet par octet `FibCPU`, `L1-Tiled` `S=1024, K=256` | `J1` |
| **`FM-09`** | `fibcpugpu range 1B..1B+4096 --format none --json` (CPU 24T) | `0 CU` | Débit `>= 3 500 t/s` (`compute_ms`), `last_bitlen = 694244757` | `J1` |
| **`FM-10`** | `fibcpugpu stride 0..100K --step Δ` pour `Δ ∈ {1, 12, 13, 92, 93, 1000}` + cas `Δ=0` (`exit 2`), `Δ>N` | `0 CU` | Parité `100 %` sur les 4 régimes, `Δ=0 → exit 2` | `J1` |
| **`FM-11`** | `fibcpugpu stream 0..50K --format sci --precision P` (`P ∈ {1, 7, 15, 34}`) | `0 CU` | `0` divergence sur `200 004` chaînes vs `FibCPU` | `J1` |
| **`FM-12`** | `fibcpugpu stream 0..100M --format digest --modulus 2^64` : CPU `1T` vs `24T` vs GPU `BlockAdd` vs `Leapfrog` | `0 CU` | Triplet `{xor64, sum64, indexed_mix_xor64}` identique (`5e63c8710f048701` / `ac5626fcced45757` / `bcd2c465d15cc36b`) | `J1` |
| **`FM-13`** | `fibcpugpu stream 0..100B --format digest --modulus 2^64` et `--format digest --precision 34` (GPU) | `0 CU` | `< 450 ms` `mod` et `< 3,5 s` `P=34`, `fallback_bf512_count=0`, `exit 0` | `J1` |
| **`FM-14`** | `fibcpugpu stream 0..10K --format sci-bin -o s.fibs` + `--format mod -o m.fibm` + `fibcpugpu verify` | `0 CU` | `"FIBS"`/`"FIBM"` v1 `SHA-256` `PASS`, rejet 1-bit corrompu `exit 3`, rejet `--zstd → exit 2` | `J1` |
| **`FM-15`** | `fibcpugpu stream 0..100B --format sci-bin -o big.fibs` (garde disque `C:`) | `0 CU` | Rejet pré-vol `exit 4` (`812,5 Go > ~498 Go` utilisables), `0` fichier créé | `J1` |
| **`FM-16`** | `fibcpugpu calc 10B --engine cuda --format bin -o f10b.fibc --json` + `fibcpugpu verify --parity` (`100M`) | `0 CU` | Parité SHA-256 `725499faec5b` (`10B`) contre `FibGPU`/`FibCPU`, `tail_zero_ok=true` | `J2` |
| **`FM-17`** | `fibcpugpu calc 50B --engine cuda --json` & `fibcpugpu calc 100B --engine cuda --spill auto --json` | `0 CU` | `verified=true`, `8` défis + Cassini + `step_check_ok` + `tail_zero_ok`, `VRAM < 13,51 Gio` | `J2` |
| **`FM-18`** | `fibcpugpu calc 100B --engine cuda --spill on --json` vs `--spill off` (test politique RAM `20,72` vs `28,80 Gio`) | `0 CU` | `--spill on` réussit sous WSL2 `31 Gio` (`memory_mode="spill-odirect"`, `0` fichier spill résiduel) ; `--spill off` sous `< 33 Gio` → `exit 4` | `J2` |
| **`FM-19`** | Injection de fautes IPC (`COMMIT`/`PROOF`/`tail_zero_ok=false`/`top_limb` erroné, test rouge → vert) | `0 CU` | Rejet `exit 3`, `0` fichier `.fibc` final créé (atomicité post-`PROOF`) | `J2` |
| **`FM-20`** | `fibcpugpu calc 10B --engine cpu --json` (repli `C2` C++20 pur sans GPU) | `0 CU` | Parité SHA-256 `725499faec5b`, `verified=true` | `J2` |
| **`FM-21`** | `fibcpugpu list 100K,1K,10K --format bin -o u.fibc` & `1K,1K,5K` & pipe non-monotone `> 256 Mio` | `0 CU` | Ordre exact restitué via `pwrite`, doublon non recalculé, pipe `> 256 Mio → exit 2` | `J3` |
| **`FM-22`** | `fibcpugpu list 1B,10B,50B,100B --format bin -o milestones.fibc --json` + `fibcpugpu verify milestones.fibc` | `0 CU` | Exact `13 971 618 624 o`, `dag_nodes=29`, `4/4` preuves `< 2 Ko` `PASS`, gain mur `>= 25 %` vs 4 ind. | `J3` |
| **`FM-23`** | `fibcpugpu calc 50B --engine cuda` sous budget VRAM contraint `<= 2,5 Gio` (repli `C(iii)` Bailey) | `0 CU` | `verified=true`, parité SHA-256 avec `C(ii-b)` | `J3` |
| **`FM-24`** | `fibcpugpu bench --warmup 1 --runs 3 10M 100M --json --out bench.json` & `fibcpugpu bench --calibrate --profile tmp_prof.json` | `0 CU` | Stats `min/median/p95/max` valides (`schema_version=1`), profil ABBA atomique écrit & rechargé | `J3` |
| **`FM-25`** | Suite consolidée `scripts/test-consolidated.{ps1,sh}` (`standard`, `high`, `extreme`, `ultra`) | `0 CU` | `fibcpugpu:cpu` et `fibcpugpu:cuda` verts en parité SHA-256 + `50B`/`100B` `ultra` | `J4` |
| **`FM-26`** | Web Cockpit (`127.0.0.1:8765`, `X-Cockpit-Token`, onglet `Experts → FibCPUGPU`) Vitest + Playwright | `0 CU` | `0` erreur console, `memory_mode` affiché, `AGENTS.md` WCAG AA/AAA & `0` inline style | `J4` |
| **`FM-27`** | `fibcpugpu colab doctor --json` & `fibcpugpu colab status --json` (`J5`) | `0 CU` | `4/4` scopes ADC, `sessions: []`, `0` secret exposé, sources CUDA prêtes pour `--remote-build` | `J5` |
| **`FM-28`** | Rejets statiques `J5` (TPU `v5e1`/`v6e1`, flags Colab sur `local`, `hybrid` sans pilier Colab, `range`/`stride --format bin`, `stream --format sci\|sci-bin\|mod`, `--workers 4`, GPU + `--workers 2`, `--keep` multi-VM, `--max-cu > hard_cap`, `bench --calibrate --target colab`) | `0 CU` | Tous rejetés immédiatement en **`exit 2`** (`0` appel `colab` CLI) | `J5` |
| **`FM-29`** | `scripts/check-colab-cpu-smoke.sh` (`F(1M)` Colab CPU `standard` + parité `FibCPU` + `0` orphelin) | `<= 0,01 CU` | `verified=true`, `sessions_leaked=0`, `fibcpugpu colab status → []` | `J5` |
| **`FM-30`** | `fibcpugpu calc 100B --target colab --accelerator cpu --high-mem --format none --max-cu 0.05 --json` (oracle distant `< 2 Ko`) | `~0,02 CU` | `verified=true`, `sha256` identique au local `100B`, `sessions_leaked=0` | `J5` |
| **`FM-31`** | `scripts/check-colab-gpu-smoke.sh` (fatbinary précompilé + cache SHA-256 + option `--remote-build` sur Colab GPU `t4`/`l4`, `F(1B)`/`F(10B)`, et `C(0)` Full-VRAM sur `a100` si opt-in) | `<= 0,15 CU` | `verified=true`, `tail_zero_ok=true`, parité SHA-256 `FibGPU`/`FibCPU`, `sessions_leaked=0` | `J5` |
| **`FM-32`** | Orchestration hybride **4 piliers** (`--target hybrid --colab-gpu t4\|l4 --colab-cpu-workers 1`) : `stream 0..100M --format digest` (invariance 4 piliers) + double certif `calc` (`sm_120` × Colab GPU `< 2 Ko`) + verrou `cockpit/` `v2-colab-mock.spec.ts` (`0 CU`) | `0 CU` mock / `<= 0,15 CU` opt-in | Digest 4 piliers bit-à-bit identique (`5e63c8710f048701 / ac5626fcced45757 / bcd2c465d15cc36b`), concordance SHA-256 `calc`, `sessions_leaked=0`, verrou `SEC-CU-01` vert | `J5` |

---

## 6. Organisation du dossier `FibCPUGPU/`, DAG Go `0-dep` et portes qualité

### 6.1 Arborescence exacte

```text
Fibonacci/
├── FibCPU/, FibPolyglotte/, FibGPU/, tests/, cockpit/, architecture/, scripts/   # Intacts (J0-J3) ; extensions J4 ciblées (tests/, cockpit/)
└── FibCPUGPU/                                    # Sous-projet autonome
    ├── PRD.md                                  # Présente spécification normative
    ├── README.md                               # Index, architecture et mesures vérifiées
    ├── ANALYSE_SOLUTIONS_CANDIDATES.md         # Synthèse comparative C1..C5
    ├── CONTEXT.md                              # Index minimal par vague (0 règle en prose accumulée, IA-R5)
    ├── Makefile                                # Portes POSIX/WSL (build, build-cpu, build-cuda, check, check-wsl)
    ├── go.mod                                  # module github.com/agbruneau/Fibonacci/FibCPUGPU (go 1.26, 0 require, 0 go.sum)
    ├── .golangci.yml                           # golangci-lint v2 (0 alerte, identique FibGPU)
    ├── .gitignore                              # build/, *.tmp, *.spill
    ├── .gitattributes                          # * text=auto eol=lf ; *.fibc, *.fibs, *.fibm, *.zst binary
    ├── dossiers/                               # Dossiers techniques & PoCs 01..09 (dont 09 Colab GPU & 4 piliers)
    ├── docs/
    │   ├── adr/                                # ADR-0001-architecture.md (verrouillant GM-SYS/EXACT/STREAM/COLAB/FIBCPU)
    │   └── audits/                             # Campagnes mesurées j1-stream.md, j2-cuda-100b.md, j3-dag.md, j5-colab-4pillars.md
    ├── .agents/skills/fibcpugpu-verify/SKILL.md  # Skill persistant de vérification binaire compilé (IA-R2)
    ├── contracts/
    │   ├── feature_map.md                      # Carte normative FM-01..FM-32 (IA-R2)
    │   ├── fib_{0,1,2,10,93,94}.fibc           # 6 vecteurs dorés alignés sur FibGPU
    │   └── cli_contract_test.go                # Tests boîte noire sur build/fibcpugpu(.exe) (0 go run)
    ├── cmd/fibcpugpu/main.go                     # Point d'entrée mince (SIGPIPE ignore, signaux, code retour)
    ├── internal/
    │   ├── arch_test.go                        # Bijection exacte 10 paquets / 11 arêtes (J0-J4) -> 11 / 12 (J5)
    │   ├── invariants_test.go                  # 11 invariants mécanisés (IA-R5)
    │   ├── dag/                                # Feuille pure : planificateur Milestone DAG, liveness, OrderMap
    │   ├── fibc/                               # Feuille pure : FIBC v1, FIBS v1, FIBM v1, sci O(1), zstd, O_DIRECT/ftruncate
    │   ├── oracle/                             # Feuille pure : 39 FORBIDDEN_PRIMES, FastDoublingModPairUint64, Binet, 3-hash
    │   ├── sysinfo/                            # Feuille pure : RAM/VRAM/NVMe/FAT32/G:, garde Theta(N^2), détection workers
    │   ├── protocol/                           # IPC JSONL protocol_version=3 (< 2 Ko), garde top_limb, rename atomique
    │   ├── bench/                              # Campagnes warmup/runs, protocole ABBA 3 tours & --calibrate (GM-FIBCPU-06)
    │   ├── cli/                                # Analyseur manuel, 8 sous-commandes (+ colab/hybrid 4 piliers J5), JSON v1, rendu
    │   └── colab/                              # [J5 opt-in uniquement] Feuille pure : client CPU+GPU, ClusterGuard, deploy/remote-build
    ├── engines/
    │   ├── common/                             # En-têtes C++20 partagés 100 % (primes_3p64, garner_192, carry_2pass, mul_sub, parallel_steal, transform_cache, bump_arena, l1_tiled, sci_stream, digest_3hash, fibc_io, protocol_jsonl, sha256_cpuid)
    │   ├── cpu/                                # build/fibcpugpu-cpu(.exe) : NTT 4-step C2, L1-Tiled, stride Q^Delta, stream AVX2
    │   └── cuda/                               # build/fibcpugpu-cuda : NTT 3x64b Winograd-5, C(0) Full-VRAM, Bailey C(iii), spill O_DIRECT, BlockAdd/Leapfrog Q^32
    └── scripts/
        ├── tools.env                           # GOLANGCI_LINT@v2.15.0, GOVULNCHECK@v1.7.0
        ├── check.ps1                           # Porte Windows PowerShell 5.1 (ASCII 7 bits pur, LF)
        ├── check.sh                            # Porte POSIX/WSL (-race, >= 90,0 %, 2>&-)
        ├── check-wsl.sh                        # Compilation + tests natifs C++20/CUDA + parité FibCPU
        ├── check-colab-cpu-smoke.sh            # [J5 opt-in uniquement] Smoke CPU <= 0,01 CU, 0 orphelin
        └── check-colab-gpu-smoke.sh            # [J5 opt-in uniquement] Smoke GPU <= 0,15 CU, 0 orphelin
```

### 6.2 Bijection exacte du DAG Go `0-dep` (`internal/arch_test.go`, `GM-SYS-09`, `GM-COLAB-08`)

Sur **`J0`–`J4` (`10` paquets exacts, `11` arêtes exactes, `4` feuilles pures, `0` cycle)** :

```go
var allowedImports = map[string][]string{
	"cmd/fibcpugpu":       {"internal/cli"},                                                                                                // 1
	"contracts":         nil,                                                                                                             // 0
	"internal":          nil,                                                                                                             // 0
	"internal/bench":    {"internal/dag", "internal/protocol"},                                                                           // 2
	"internal/cli":      {"internal/bench", "internal/dag", "internal/fibc", "internal/oracle", "internal/protocol", "internal/sysinfo"}, // 6
	"internal/dag":      nil,                                                                                                             // 0 (feuille pure)
	"internal/fibc":     nil,                                                                                                             // 0 (feuille pure)
	"internal/oracle":   nil,                                                                                                             // 0 (feuille pure)
	"internal/protocol": {"internal/dag", "internal/oracle"},                                                                             // 2
	"internal/sysinfo":  nil,                                                                                                             // 0 (feuille pure)
}
```

- **Somme vérifiée** : `1 + 0 + 0 + 2 + 6 + 0 + 0 + 0 + 2 + 0 = 11` arêtes exactes (`10` paquets).
- **Évolution `J5` (`T16`)** : ajout de l'unique feuille `"internal/colab": nil` (regroupant Colab CPU + Colab GPU + déploiement/`remote-build` + `ClusterGuard`) et de l'unique arête `"internal/cli" → "internal/colab"` (où `internal/cli` porte l'orchestration 4 piliers `--target hybrid`) → **`11` paquets / `12` arêtes / `5` feuilles pures** (zéro 12e paquet), couplée à `TestZeroCULocalPaths` vérifiant qu'aucun autre paquet n'importe `internal/colab` ni n'évoque `--target colab` / `--target hybrid`.

### 6.3 Build et portes qualité mécaniques (`GM-SYS-10`)

- **Compilation C++20 & CUDA** : `fibcpugpu-cpu(.exe)` compilé par `g++ 13.3+` (WSL2 et MinGW-w64) avec `-std=c++20 -O3 -march=haswell -mavx2 -mbmi2 -madx -pthread -Wall -Wextra -Werror` (zéro `-msha` statique, zéro `-mavx512*`) ; `fibcpugpu-cuda` compilé par `nvcc 13.0` (`-std=c++20 -O3 -gencode arch=compute_75,code=sm_75 ... -gencode arch=compute_120,code=sm_120 -gencode arch=compute_90,code=compute_90 --cudart static`, `0` spill de registres vérifié via `--ptxas-options=-v` ; cible `remote-build` portable `CUDA 12.x/13.x` en `T17`).
- **Portes Go (`scripts/check.ps1` & `scripts/check.sh`)** : `check.ps1` strictement **ASCII 7 bits pur + LF + PS 5.1** (`Set-StrictMode -Version Latest`, zéro `&&`/`||`/`$IsWindows`/`Set-Content -Encoding UTF8`). Enchaînement : `go build ./...` → `go list -m all` (`1` module, `0` dépendance) → build `build/fibcpugpu(.exe)` → `go vet` → `go test [-race] -shuffle=on -count=1 -coverprofile` → `TestArchitectureLayering` + `TestRepoInvariants` → validation des 6 vecteurs dorés `contracts/fib_*.fibc` → smoke `--version` (+ `2>&-` en `check.sh`) → `golangci-lint` (`0` alerte) → couverture **`>= 90,0 %`** → `govulncheck` (`0` CVE).
- **11 invariants mécanisés (`internal/invariants_test.go`, `IA-R5`)** : `EncodingAndLF`, `PowerShell51Rules`, `ZeroThirdPartyDeps`, `NoGoRunInContracts`, `NoUnjustifiedNolint`, `NoShellInjection` (`SEC-EXEC-01`), `ZeroColabAndZeroCU` (remplacé en `J5` par `TestZeroCULocalPaths` + **`NoColabTPU`**), `SkillsHygiene` (absence de `../.agents/skills.json`), `NoNeighborInternalImports`, `GoldenVectorsAligned`, `NoBase10Residuals`.

---

## 7. Intégration normative avec `tests/` et `cockpit/` (`J4`, `GM-SYS-11`, `GM-SYS-12`)

### 7.1 Suite consolidée `tests/` (`0 CU` strict et permanent)

1. **`tests/runner/targets.go`** : ajout d'`ApproachFibCPUGPU = "FibCPUGPU"` et des deux cibles locales `0 CU` :
   - `FibCPUGPUCPU TargetID = "fibcpugpu:cpu"` (`MaxSingleN = 10_000_000_000`, `SupportsList = true`, `SupportsSci = true`, `SupportsRawFIBCStdout = true`) ;
   - `FibCPUGPUCUDA TargetID = "fibcpugpu:cuda"` (`MaxSingleN = 100_000_000_000`, `SupportsList = true`, `SupportsSci = true`, validation `COMMIT_ITEM+PROOF_ITEM` JSON `schema_version = 1` au-delà de `10M`).
2. **`tests/runner/tier.go` & `tests/highvalue/`** : intégration de `fibcpugpu:cpu` et `fibcpugpu:cuda` en parité SHA-256 bit-à-bit sur `standard` (`1M..10M`), `high` (`100M..1B`) et `extreme` (`10B`), plus ajout du 4e palier opt-in **`TierUltra Tier = "ultra"`** (`tierRank = 4`, `FIB_TEST_TIER=ultra`) validant `F(50B)` et `F(100B)` (`< 2 Ko` + `8` premiers + Binet `sci` + `cassini_ok` + `step_check_ok` + `tail_zero_ok`) et la parité `stream 0..1B` (`digest` 3-hash CPU ≡ GPU). `ErrColabForbidden` reste **inviolable** même après `J5`.

### 7.2 Web Cockpit `cockpit/` (conforme `AGENTS.md` et invariants `SEC-*`)

1. **Adaptateur boîte noire `cockpit/internal/adapters/fibcpugpu/`** : appelle `build/fibcpugpu(.exe)` via `proc.RunStreamed` (zéro import `FibCPUGPU/internal/...`, zéro shell `SEC-EXEC-01`, `127.0.0.1` + `X-Cockpit-Token` hors URL `SEC-NET`, `os.Root` strict et `architecture/presentation.html` hors `os.Root` `SEC-FS`, rejet `G:`/`FAT32`).
2. **`cockpit/internal/adapters/exitnorm.go`** : ajout de `ModuleFibCPUGPU = "fibcpugpu"` et `normalizeFibCPUGPUExit` mappant `{0, 2, 3, 4, 5}`, `mem_available_bytes=` → `ERR_PREFLIGHT_RAM` (`ErrorActionAdjustMemoryLimit`) et `disk_required_bytes=` → `ERR_RUNTIME_IO`.
3. **Frontend `cockpit/web/`** : onglet **`FibCPUGPU`** sous la vue `Experts` (`g e`) exposant `calc`, `list` (graphe DAG), `range`, `stride`, `stream`, `doctor` et le badge `memory_mode` (`"ram"` `28,8 Gio` vs `"spill-odirect"` `20,7 Gio`). Conformité stricte [`AGENTS.md`](../AGENTS.md) : **Black Dark Blueprint** (`@layer reset, tokens, base, layout, components, views, utilities`), WCAG AA `>= 4.5:1` / 1.4.11 `>= 3.0:1` / AAA `high-contrast`, **`0` prop `style={{...}}`**, zéro CDN, zéro dépendance npm lourde, zéro `@ts-ignore`/`eslint-disable`. En `J5` (`T19`), l'activation opt-in `--target colab|hybrid` (CPU + GPU Colab) est verrouillée derrière `ColabConfirmModal` + `BudgetGuard` (*One-Way Door* `SEC-CU-01`, double tolérance `schema_version` `1` et `2` dans `cockpit/internal/colab/adapter.go`) affichant les tarifs CU/h réels, `--max-cu` et `cu_delta`.

---

## 8. Stratégie de tests, gouvernance IA (`IA-R1`–`IA-R5`) et critères d'acceptation (`A1`–`A10`)

### 8.1 Cadre normatif `IA-R1`–`IA-R5` et matrice *One-Way Doors* (`IA-R4`)

| Règle | Intitulé normatif | Mise en œuvre mécanique dans `FibCPUGPU/` |
|---|---|---|
| **`IA-R1`** | *Preuve exécutable obligatoire* | Aucun ticket (`T01`–`T19`) ni jalon (`J0`–`J5`) n'est clos sans commande exécutée, code retour, sortie réelle et artefact vérifié (`docs/audits/`). |
| **`IA-R2`** | *Exercice utilisateur sur binaire compilé* | `contracts/feature_map.md` (`FM-01`..`FM-32`) et `.agents/skills/fibcpugpu-verify/SKILL.md` rejoués sur `build/fibcpugpu(.exe)` (jamais `go run`, gardé par `NoGoRunInContracts`). |
| **`IA-R3`** | *Séparation stricte Builder ≠ Grader* | Revue indépendante en contexte vierge sur chaque jalon, moteur natif, suite de tests et audit ; recherche active de faux verts, tests miroirs et chiffres non sourcés ; oracles 100 % déterministes (jamais un juge LLM). |
| **`IA-R4`** | *Verrouillage des One-Way Doors* | Blocages durs techniques et approbation humaine obligatoire sur les portes à sens unique ci-dessous. |
| **`IA-R5`** | *Correction → Contrôle déterministe* | Toute erreur capturée devient un test ou invariant (`internal/invariants_test.go`) prouvé rouge → vert ; zéro commentaire-alibi, zéro `//nolint` / `@ts-ignore`, `CONTEXT.md` borné à un index minimal. |

| Catégorie de porte | Actions concernées | Régime de verrouillage (`IA-R4`) |
|---|---|---|
| **One-Way Door — Isolation monorepo** | Toute écriture hors `FibCPUGPU/` (en `J0`–`J3`, et hors `tests/`/`cockpit/` en `J4`) ou création de `../.agents/skills.json` | **Interdiction dure absolue** : vérifiée par `git status --porcelain` et `SkillsHygiene` à chaque porte `check*`. |
| **One-Way Door — Contrats durables** | Rupture `"FIBC"` v1 / `"FIBS"` v1 / `"FIBM"` v1, IPC `protocol_version = 3`, CLI `{0,2,3,4,5}`, JSON `schema_version = 1`, `39` `FORBIDDEN_PRIMES`, digest 3-hash | **Gelé dès `J0`/`J1`** : modification uniquement sur révision PRD/ADR approuvée + mise à jour des vecteurs dorés `contracts/`. |
| **One-Way Door — Sécurité disque & exécution** | Écriture sur `G:`/`FAT32` (`> 4 Gio` ou `--spill-dir`), désactivation garde $\Theta(N^2)$ disque, ajout d'invocation shell (`SEC-EXEC-01`) | **Blocage dur `exit 4` / AST** : non contournable par drapeau utilisateur. |
| **One-Way Door — Budget CU Google Colab (`J5`)** | Toute invocation `--target colab\|hybrid` (`T16`–`T19`), allocation VM CPU/GPU, smoke `check-colab-{cpu,gpu}-smoke.sh`, modification plafonds `--max-cu` (`GM-COLAB-12`) ou ajout TPU | **Opt-in explicite + blocage dur** : défaut `local` (`0 CU`), `TestZeroCULocalPaths`, `NoColabTPU` (TPUs `v5e1`/`v6e1` → `exit 2`), `ErrColabForbidden` (`tests/`), `ClusterGuard` armé avant `colab new`, `sessions_leaked == 0`, double garde pré-vol + coupe-circuit chronomètre mur (`GM-COLAB-12`), smoke CPU `<= 0,01 CU` / GPU `<= 0,15 CU`. |
| **One-Way Door — Qualité & Git** | Abaissement couverture `< 90,0 %`, affaiblissement `.golangci.yml`, `--no-verify`, `force push`, `reset --hard`, réécriture d'historique publié | **Interdiction dure / approbation humaine obligatoire**. |
| **Two-Way Door — Boucles locales réversibles** | Édition interne `FibCPUGPU/`, optimisation noyaux C++/CUDA, ajout tests/invariants, mises à jour `feature_map.md` / `fibcpugpu-verify` (`0 CU`) | **Automatisable** sous `make check`, `scripts/check.ps1`, `scripts/check-wsl.sh` et `fibcpugpu-verify`, puis revue *Grader* (`IA-R3`). |

### 8.2 Seams TDD et oracles externes non tautologiques (`IA-R3`)

1. **Oracles statiques & dynamiques** : 6 vecteurs dorés `contracts/fib_{0,1,2,10,93,94}.fibc`, `../FibCPU/internal/fibonacci/testdata/fibonacci_golden.json` (26 cas), `../FibCPU/fibcalc` (parité SHA-256 `0..10^8` + `sci 0..50 000`), `../FibGPU/build/fibgpu` (`1B`, `10B`), `GMP mpn_sqr` (carrés saturés `0xffffffffffffffff`), `FastDoublingModPairUint64` (8 premiers aléatoires disjoints des `39` `FORBIDDEN_PRIMES`), Binet `Decimal` 250 chiffres, identité de Cassini et divisibilité `F(m) | F(km)`.
2. **Quatre seams TDD** : (a) `internal/cli` + binaire compilé `contracts/cli_contract_test.go`, (b) feuilles `dag`/`fibc`/`oracle`/`sysinfo` + `protocol` (injection fautes rouge → vert → `exit 3`), (c) moteurs natifs `fibcpugpu-cpu` et `fibcpugpu-cuda` (tests unitaires C++/CUDA `p1/p2/p3`, Winograd-5, Garner 192b, `O_DIRECT`, `L1-Tiled`, `Q^Δ`, `Q64.64`/`Q116.76` + `BF512` forcé, 3-hash 7-voies), (d) en `J5`, `internal/colab` derrière `CommandRunner` simulé (`0 CU`).

### 8.3 Critères d'acceptation globaux (`A1`–`A10`) et *Definition of Good* (`IA-R1`)

*Definition of Good* : aucun critère `A1`–`A10` n'est réputé atteint sans preuve exécutable (`IA-R1`), exercice du binaire compilé (`IA-R2`) et revue indépendante *Builder ≠ Grader* (`IA-R3`).

- **`A1` — Socle Go `0-dep`, isolation et portes qualité** : `scripts/check.ps1` (Win PS 5.1) et `scripts/check.sh` (WSL2 `-race`) verts, `0` dépendance Go tierce, `0` alerte `golangci-lint`/`govulncheck`, couverture Go `>= 90,0 %`, `arch_test.go` (`10` paquets / `11` arêtes en `J0`–`J4`) et `11` invariants verts, `FM-01`–`FM-06` `PASS`, `git status` isolé à `FibCPUGPU/`.
- **`A2` — Moteur `C5` Modes 1–2 (`range` & `stride`)** : parité octet par octet `range` contre `FibCPU`, débit mesuré `>= 3 500 t/s` à `1B` (`L1-Tiled` 24T), parité `100 %` sur les 4 régimes `stride` (`Δ ∈ {1..1000}` + limites), garde pré-vol $\Theta(N^2)$ et rejet `G:`/`FAT32` prouvés rouge → vert (`FM-08`–`FM-10`).
- **`A3` — Moteur `C5` Mode 3 (`stream 0..100B`) & formats `"FIBS"`/`"FIBM"`** : `0` divergence caractère-pour-caractère `sci-stream` sur `200 004` chaînes `FibCPU` + `14 240` chaînes Binet `1M..100B` + `BF512` forcés ; `0..100B` GPU `< 50 ms` (`mod` brut), `< 450 ms` (`mod` 3-hash), `< 2,0 s` (`P=7`) et `< 3,5 s` (`P=34`, `BF512_hits = 0`) ; invariance 7-voies du digest 3-hash et détection permutation ; aller-retour `"FIBS"`/`"FIBM"` v1 `SHA-256` `PASS` (`FM-11`–`FM-15`).
- **`A4` — Moteur exact `C3` (`cuda-3p64`) `1B..100B` local (`0 CU`)** : parité `0` écart vs `GMP mpn_sqr` sur limbes saturés `0xffffffffffffffff` ; parité SHA-256 `"FIBC"` v1 contre `FibCPU`/`FibGPU` sur `1M..10B` ; certification complète `< 2 Ko` (`8` premiers hors `39` `FORBIDDEN_PRIMES`, `cassini_ok`, `step_check_ok`, `tail_zero_ok`) de **`F(50B)`** et **`F(100B)`** en local (`VRAM < 13,51 Gio`), plus repli CPU `C2` validé jusqu'à `10B` (`FM-16`, `FM-17`, `FM-20`).
- **`A5` — Politique RAM adaptative `31`/`52 Gio` & atomicité** : preuve réelle de `F(100B)` en mode `"spill-odirect"` (`<= 21 Gio` pic RAM, `Δ Cached ≈ 0`, `0` fichier spill résiduel) sous WSL2 `31,03 Gio` sans `.wslconfig` **et** en mode `"ram"` (`<= 29 Gio`) dès `>= 33 Gio` ; injection de fautes `COMMIT`/`PROOF`/`tail_zero_ok`/`top_limb` prouvée rouge → vert (`exit 3`, zéro `.fibc` partiel, `FM-18`, `FM-19`).
- **`A6` — Ordonnanceur `C4` (`Milestone DAG`) & repli `C(iii)` Bailey** : exécution complète `fibcpugpu list 1B,10B,50B,100B` (`13 971 618 624 o`, `dag_nodes = 29`, `4/4` preuves `PASS`, `fibcpugpu verify` `PASS`) avec gain mur mesuré `>= 25 %` vs 4 calculs indépendants ; listes non triées, doublons et pipe `> 256 Mio → exit 2` validés ; repli `C(iii)` Bailey validé à `50B`/`100B` sous budget VRAM `<= 2,5 Gio` (`FM-21`–`FM-24`).
- **`A7` — Intégration `tests/` (`J4`, `0 CU`)** : `scripts/test-consolidated.{ps1,sh}` vert sur `standard`, `high`, `extreme` et `ultra` (`fibcpugpu:cpu`, `fibcpugpu:cuda`, `ErrColabForbidden` intact, `FM-25`).
- **`A8` — Intégration `cockpit/` (`J4`, `0 CU`)** : adaptateur boîte noire `fibcpugpu`, `exitnorm.go`, vue `Experts → FibCPUGPU` conforme `AGENTS.md`, Vitest + Playwright + invariants `cockpit` verts (`FM-26`).
- **`A9` — Discipline de vérification IA (`IA-R1`–`IA-R5`)** : dossiers de preuve complets, `feature_map.md` + `fibcpugpu-verify` synchronisés et rejoués, revues *Builder ≠ Grader* archivées, `0` contournement lint/type, `CONTEXT.md` minimal.
- **`A10` — Support opt-in Google Colab CPU + GPU & orchestration 4 piliers (`J5`, post-`J4`)** : `internal/colab` feuille pure (`11` paquets / `12` arêtes), `TestZeroCULocalPaths` + `NoColabTPU` + `NoShellInjection` verts, palier `C(0)` Full-VRAM + `--remote-build` repli validés (`T17`), rejets statiques `exit 2` (TPU/`bin`/`stream` fichiers/WAN `> 256 Mio`), `scripts/check-colab-cpu-smoke.sh` (`<= 0,01 CU`), `scripts/check-colab-gpu-smoke.sh` (`<= 0,15 CU`), oracle distant `F(100B)` (`< 2 Ko`) et hybride 4 piliers (`FM-27`–`FM-32`) prouvés avec **`sessions_leaked == 0`** et verrou `cockpit/` `SEC-CU-01` (`v2-colab-mock.spec.ts`).

---

## 9. Feuille de route (`J0`–`J4` local `0 CU` + `J5` opt-in 4 piliers) et catalogue de tickets atomiques (`T01`–`T19`)

### 9.1 Jalons

Chaque jalon est clos uniquement après dossier de preuve (`IA-R1`), rejeu `fibcpugpu-verify` (`IA-R2`), revue *Builder ≠ Grader* (`IA-R3`), contrôle des *One-Way Doors* (`IA-R4`) et contrôle `internal/invariants_test.go` (`IA-R5`) :

- **`J0` (`T01`–`T03`) — Socle Go `0-dep`, formats binaires, oracle & gardes pré-vol (`0 CU`)** : livre l'arborescence, `arch_test.go` (`10`/`11`), `invariants_test.go` (`11`), `feature_map.md` + `fibcpugpu-verify`, `"FIBC"`/`"FIBS"`/`"FIBM"`, `39` `FORBIDDEN_PRIMES`, `protocol_version = 3`, `doctor`, `verify` et garde $\Theta(N^2)$.
- **`J1` (`T04`–`T07`) — Socle C++20 unifié et moteur `C5` complet (`range`, `stride`, `stream 0..100B`, `0 CU`)** : livre `engines/common/*.hpp`, `fibcpugpu-cpu`, `L1-Tiled`, `stride` 4 régimes, `sci-stream` `Q64.64`/`Q116.76`+`BF512`, `BlockAdd`/`Leapfrog Q^32` CUDA et digest 3-hash certifié 7-voies.
- **`J2` (`T08`–`T10`) — Moteur exact `C3` (`cuda-3p64`) `1B..100B` local, politique RAM `O_DIRECT` & repli `C2` (`0 CU`)** : livre les noyaux CUDA 3×64b Winograd-5 (`C(ii-b)` + `C(i)`), `k_check_tail_zero`, pipeline 3 étages + Garner 192b, `"spill-odirect"` `20,72 Gio`, repli `C2`, et audit mesuré `docs/audits/j2-cuda-100b.md` certifiant `50B` et `100B` en local.
- **`J3` (`T11`–`T13`) — Ordonnanceur `C4` (`Milestone DAG`), repli `C(iii)` Bailey & `bench` (`0 CU`)** : livre le DAG complet (`1B,10B,50B,100B` `13,97 Go`), `C(iii)` Bailey (`<= 2,2 Gio` VRAM), `fibcpugpu bench` et l'audit `docs/audits/j3-dag.md`.
- **`J4` (`T14`–`T15`) — Intégration monorepo `tests/` + `cockpit/` & clôture locale (`0 CU`)** : intègre `fibcpugpu:cpu`/`fibcpugpu:cuda` + `TierUltra` dans `tests/`, l'adaptateur boîte noire + onglet `Experts → FibCPUGPU` dans `cockpit/`, met à jour `FibCPUGPU/README.md` en chiffres 100 % mesurés et valide la non-régression globale du monorepo.
- **`J5` (`T16`–`T19`, optionnel post-`J4`) — Support opt-in Google Colab CPU + GPU & orchestration 4 piliers (`--target colab|hybrid`)** : livre la feuille pure `internal/colab` (`11`/`12`, CPU + GPU `t4|l4|a100|h100|g4`, `ClusterGuard`, déploiement fatbinary + `--remote-build` repli), le palier CUDA `C(0)` Full-VRAM (`A100`/`H100`), le câblage CLI 4 piliers (`hybrid` sharding *pull-queue* + double certif `< 2 Ko`), `check-colab-{cpu,gpu}-smoke.sh` et l'exposition derrière `one-way door` dans `cockpit/`.

### 9.2 Catalogue des tickets atomiques (`T01`–`T15` noyau `0 CU` + `T16`–`T19` opt-in `J5`)

| Ticket | Jalon | Titre | Bloqueurs | Seams TDD & parcours `FM-*` | Livrables et commande de validation (`IA-R1`–`IA-R5`) |
|---|---|---|---|---|---|
| **`T01`** | `J0` | Socle `FibCPUGPU/`, portes qualité, DAG Go `10/11` et contrat CLI noyau | Aucun | `internal/cli`, `arch_test.go`, `invariants_test.go`, `contracts/cli_contract_test.go` · `FM-01`–`FM-03` | `go.mod` (`0-dep`), `Makefile`, `scripts/{tools.env,check.ps1,check.sh}`, `.golangci.yml`, `.gitattributes`, `CONTEXT.md`, `docs/adr/0001-architecture.md`, `contracts/feature_map.md`, `.agents/skills/fibcpugpu-verify/SKILL.md`, analyseur CLI manuel, `EPIPE`/`2>&-`. Valid : `scripts/check.ps1` + `make check` + `fibcpugpu-verify`. |
| **`T02`** | `J0` | Formats `"FIBC"`/`"FIBS"`/`"FIBM"` v1, oracle `39` premiers et `verify` | `T01` | `internal/fibc`, `internal/oracle` (0 alloc, Binet, `39` `FORBIDDEN_PRIMES`, 3-hash) · `FM-05` | Paquets `fibc` et `oracle`, 6 vecteurs dorés `contracts/fib_*.fibc`, `fibcpugpu verify` (`.fibc`, `.fibc.zst`, `.fibs`, `.fibm`, `--parity`), tests corruption/troncature rouge → vert. Valid : `make check` + `fibcpugpu verify` sur vecteurs. |
| **`T03`** | `J0` | Sondes système `sysinfo`, gardes pré-vol $\Theta(N^2)$/`FAT32`, protocole IPC v3 et `doctor` | `T02` | `internal/sysinfo`, `internal/protocol` (machine à états + injection fautes → `exit 3`) · `FM-04`, `FM-06` | Détection RAM/VRAM/NVMe/FAT32/`G:`, formule `D_req`, `fibcpugpu doctor --json`, protocole `protocol_version = 3` (`< 2 048 o`, `top_limb`, rename atomique). Valid : `make check` + `FM-04`/`FM-06` sur binaire compilé. |
| **`T04`** | `J1` | Socle C++20 `engines/common/*.hpp` (`SB→KA→T3`, `parallelSteal`) et moteur `range` (`L1-Tiled`) | `T03` | `engines/common/`, `engines/cpu/` (`fibcpugpu-cpu`), parité `FibCPU` · `FM-07`–`FM-09` | En-têtes partagés (`primes_3p64`, `garner_192`, `carry_2pass`, `mul_sub` `SB→KA→Toom-3` `32/48` & `384/512`, `parallel_steal` `8P+16E` + plancher `512` limbes `a² ‖ c²`, `bump_arena`, `l1_tiled`, `sha256_cpuid` dynamique, `protocol_jsonl`), `fibcpugpu-cpu(.exe)` (`-march=haswell -mavx2 -mbmi2 -madx`), `Ordered Ring Buffer` `O_DIRECT`+`ftruncate`. Valid : `scripts/check-wsl.sh` + `>= 3 500 t/s` à `1B`. |
| **`T05`** | `J1` | Mode `stride` (`A..B --step Δ`, 4 régimes $Q^\Delta$ + `TransformCache REV-14`) | `T04` | Tests C++ & Go `stride` `Δ ∈ {1..1000}` + limites (`Δ=0`, `Δ>N`, `A=B=0`) + cache `REV-14` · `FM-10` | Noyau $Q^\Delta$ 1-limbe fusionné 1-passe (`[13,92]`), `isFibSymMatrix` (`3` produits) + `engines/common/transform_cache.hpp` (`REV-14`, `0` alloc clé, cap `<= 512 Mio`) pour `>= 93`, aiguillage `L_Δ < 0,5 L_B^{0,8}`, `fibcpugpu stride`. Valid : `scripts/check-wsl.sh` + parité `100 %` `0..100K`. |
| **`T06`** | `J1` | Moteur `sci-stream` `P=1..34` (`Q64.64`/`Q116.76` + `BF512`) & formats `"FIBS"`/`"FIBM"` | `T04` | Parité `200 004` chaînes `FibCPU` + `14 240` Binet `1M..100B` + `BF512` forcé · `FM-11`, `FM-14`, `FM-15` | `engines/common/sci_stream.hpp`, `digest_3hash.hpp`, sérialiseurs `"FIBS"`/`"FIBM"` v1, garde `zstd` (`exit 2` sur `digest`/`sci-bin`/`mod`), `fibcpugpu stream` CPU. Valid : `0` divergence + aller-retour `verify`. |
| **`T07`** | `J1` | Moteur `stream` GPU CUDA (`BlockAdd`, `Leapfrog Q^32`, `smem 32×33`, `0..100B`) | `T06` | Invariance 7-voies `0..100M` (`CPU 1..24T ≡ GPU`), permutation, débit `0..100B` · `FM-12`, `FM-13` | `engines/cuda/` noyau `stream` (`mod` + `sci` `Q64.64`/`Q116.76` + `BF512` + 3-hash), audit `docs/audits/j1-stream.md`. Valid : `0..100B` `< 450 ms` `mod` 3-hash / `< 3,5 s` `P=34` + revue `IA-R3`. |
| **`T08`** | `J2` | Noyaux CUDA NTT 3×64 bits (`p1` Goldilocks, `p2`/`p3` Mont, Winograd-5, sentinelle) | `T03`, `T07` | Tests CUDA `100k` mulmod, `0` spill `ptxas`, parité `GMP mpn_sqr` saturé `0xffffffffffffffff`, sentinelle 1-bit · `FM-16` | `engines/cuda/ntt_3p64.cu`, twiddles `81 960 o`, `k_check_tail_zero`, modes `C(ii-b)` (`5·2^27`) et `C(i)` (`5·2^28`). Valid : `0` écart GMP + `>= 150 G-papillons/s` sur RTX 5080. |
| **`T09`** | `J2` | Pipeline asynchrone 3 étages, politique RAM `"spill-odirect"` & moteur `C2` CPU (`auto=100M`) | `T04`, `T08` | Tests `"ram"` vs `"spill-odirect"` (`Δ Cached ≈ 0`), injection fautes IPC (`exit 3`, `0` `.tmp`), `C2` `10B` · `FM-17`–`FM-20` | Pipeline 3 étages + Garner 192b *in-place* + éviction `O_DIRECT` `20,72 Gio` (`posix_fallocate`, `--spill auto\|off\|on`), moteur `C2` NTT 4-step 3×64b radix-4/Montgomery (`seuil 8 192 limbes` 24T / `32 768` 1T, `parallelSteal`), bascule `--engine auto = 100M`, intégration `fibcpugpu calc`. Valid : `FM-16`–`FM-20` + `F(50B)`/`F(100B)` local `PASS`. |
| **`T10`** | `J2` | Audit certifié `1B..100B` local (`"ram"` vs `"spill-odirect"`) | `T09` | Rejeu `fibcpugpu-verify` `J2` + parité `FibCPU`/`FibGPU` `1M..10B` · `FM-16`–`FM-20` | `docs/audits/j2-cuda-100b.md` (mesures réelles `1B`, `10B`, `50B`, `100B`, pics RAM/VRAM, preuves `< 2 Ko`), mise à jour `CONTEXT.md` (`J2→J3`). Valid : revue indépendante *Builder ≠ Grader* (`IA-R3`). |
| **`T11`** | `J3` | Planificateur `Milestone DAG` (`C4`, `localFFTCache`) & `fibcpugpu list` (ordre, doublons, `pwrite`) | `T09` | `internal/dag` (`math/big` + Cassini, `F(93)`, non trié, doublons, pipe `> 256 Mio → exit 2`) · `FM-21`, `FM-22` | `internal/dag/`, opérations `TRIPLE`/`QUINTUPLE(Phi)` + `localFFTCache` intra-pas dans `fibcpugpu-cuda`/`fibcpugpu-cpu`, offsets Binet `pwrite`, `fibcpugpu list`. Valid : `fibcpugpu list 1B,10B,50B,100B` `13 971 618 624 o`, `4/4` preuves `PASS`, `>= 25 %` gain mur. |
| **`T12`** | `J3` | Repli hors-VRAM `C(iii)` Bailey 4-step (`<= 2,2 Gio` VRAM, `250B+`) | `T09` | Validation `50B`/`100B` sous budget VRAM contraint `<= 2,5 Gio` + parité SHA-256 `C(ii-b)` · `FM-23` | `engines/cuda/bailey_4step.cu`, sélection automatique `V_budget < 10,8 Gio` ou `n > 100B`. Valid : `FM-23` `PASS`, `VRAM <= 2,2 Gio`. |
| **`T13`** | `J3` | Commande `fibcpugpu bench` (ABBA + `--calibrate`) et audit consolidé `J3` (DAG + Bailey) | `T11`, `T12` | `internal/bench` (ABBA 3 tours, `min/median/p95/max`, `--calibrate --profile` atomique, JSON v1) · `FM-24` | `internal/bench/` (`GM-FIBCPU-06`), `docs/audits/j3-dag.md` (`benchstat` ABBA DAG vs 4 ind., Bailey, `spill-odirect`), mise à jour `CONTEXT.md` (`J3→J4`). Valid : `make check` + `FM-21`–`FM-24` + revue `IA-R3`. |
| **`T14`** | `J4` | Intégration `tests/` (`fibcpugpu:cpu`, `fibcpugpu:cuda`, `TierUltra`, `0 CU`) | `T13` | `tests/runner/`, `tests/conformance/`, `tests/highvalue/` (`standard`..`ultra`) · `FM-25` | Ajout cibles `FibCPUGPU` et 4e palier `TierUltra` (`FIB_TEST_TIER=ultra`), 0 régression sur les 11 cibles / 28 tests existants. Valid : `scripts/test-consolidated.{ps1,sh}` (`0 CU`) vert. |
| **`T15`** | `J4` | Intégration `cockpit/` (`AGENTS.md`), documentation 100 % mesurée & clôture `J4` | `T14` | `cockpit/internal/adapters/fibcpugpu/`, `exitnorm.go`, `cockpit/web/` Vitest + Playwright · `FM-26` | Adaptateur boîte noire, onglet `Experts → FibCPUGPU` (Black Dark Blueprint, `0` inline style), `FibCPUGPU/README.md` 100 % mesuré, `ADR-0001` *Accepted*. Valid : portes `FibCPUGPU/`, `tests/` et `cockpit/` vertes + revue `IA-R3` + approbation *One-Way Door* (`IA-R4`). |
| **`T16`** | `J5` | *(Opt-in)* Feuille pure `internal/colab` (CPU + GPU `t4/l4/a100/h100/g4`, `ClusterGuard`, deploy/remote-build, `0 CU` mock) | `T15` | `internal/colab` sur `CommandRunner` simulé, `TestZeroCULocalPaths`, `NoColabTPU`, `arch_test.go` (`11`/`12`) · `FM-27` | Client `--auth=adc` (`wsl.exe -e /usr/bin/env`, `0` shell, normalisation `lower→UPPER` anti-fallback `A100`), `ClusterGuard` `WithoutCancel(30s)`, `StopAll` 2 passes `[?]`, `EnsureBinaryDeployed` (fatbinary défaut) + `DeployRemoteCUDABuild` (`os.OpenRoot` + cache SHA-256), `budget.go` multi-profils + coupe-circuit mur. Valid : `make check` (`0 CU`) + revue `IA-R3`. |
| **`T17`** | `J5` | *(Opt-in)* Palier CUDA **`C(0)` Full-VRAM** (`A100`/`H100`) & cible `remote-build` portable `CUDA 12.x/13.x` | `T16` | Aiguillage 6 sous-paliers (`C(0-direct)`/`C(0-kara)`/`C(i)+`/`C(ii-b)`/`C(i)`/`C(iii)`), `0` spill PTX, parité `GMP`, simulation `0 CU` · `FM-31` *(build)* | Noyau `C(0)` Full-VRAM (`38,89` / `33,89 Gio` à `100B`, `19,74 Gio` à `50B`, `0` PCIe inter-étapes, extension `250B` `3·2^30` `C(i)-2buf` / `500B` `3·2^31`), cible `remote-build` dans `engines/cuda/Makefile` (`nvcc -arch=native`, `CUDA 12.x/13.x`). Valid : `scripts/check-wsl.sh` (`0 CU`, `0` spill) + revue `IA-R3`. |
| **`T18`** | `J5` | *(Opt-in)* Câblage CLI `--target colab\|hybrid` (4 piliers), sharding *pull-queue* & rejets statiques `exit 2` | `T16`, `T17` | Tests contrat `FM-27`/`FM-28` + mock hybride 4 piliers (`0` appel réseau, rejets TPU/WAN/flags) · `FM-27`, `FM-28`, `FM-32` *(mock)* | `cmd_colab.go`, `colab_exec.go`, `hybrid_exec.go` (double certif `calc` `< 2 Ko`, lots `list`, file *pull-queue* `range`/`stride`/`stream` + 3-hash N-voies), pré-vol `--high-mem` (`cpu`/`t4 > 10B`) & `--max-cu` (`exit 4`). Valid : `make check` (`0 CU`) + `FM-27`/`FM-28`. |
| **`T19`** | `J5` | *(Opt-in)* Smoke gates CPU+GPU (`check-colab-{cpu,gpu}-smoke.sh`), audit `j5-colab-4pillars.md` & verrou `cockpit/` `SEC-CU-01` | `T18` | Smoke CPU `<= 0,01 CU` + GPU `<= 0,15 CU`, oracle `100B` + hybride 4 piliers, `sessions: []`, `v2-colab-mock.spec.ts` · `FM-29`–`FM-32` | `scripts/check-colab-cpu-smoke.sh`, `scripts/check-colab-gpu-smoke.sh`, `docs/audits/j5-colab-4pillars.md`, exposition `cockpit/` (`internal/colab/adapter.go` double `schema_version 1/2` + `FibCpuGpuExpertView.tsx` + `ColabConfirmModal` + `BudgetGuard`). Valid : `FM-29`–`FM-32`, `sessions_leaked == 0`, revue `IA-R3` + approbation `IA-R4`. |

---

## 10. Hors périmètre

Sont explicitement exclus de ce PRD :
- **Google Colab TPU (`v5e1`/`v6e1`) et multi-GPU Colab simultané (`> 1` GPU actif)** : `FibCPUGPU` interdit tout TPU (`exit 2`, `NoColabTPU`) et respecte le plafond plateforme Google Colab d'au plus `1` GPU actif simultané (`HTTP 503` mesuré au-delà) ; les jalons noyau `J0`–`J4` et toute la suite `tests/` demeurent strictement **`0 CU`** sans aucun code Colab.
- **Conversion base 10 complète** (`--export-dec`, `-last-digits`, décimalisation intégrale $O(M(B)\log B)$), liste exacte contiguë `0..N` hors garde $\Theta(N^2)$, et écriture sur volumes réseau/`FAT32` (`G:`).
- **Dépendances tierces Go** (`go.mod` `0 require`, `0 go.sum`), **Rust** et **Mojo** dans `FibCPUGPU/` (écartés par PoC-1 et `02`), **délégation boîte noire à `FibCPU`**, **portage `bigfft` (anneaux de Fermat)**, `MatrixExponentiationCalculator`/Strassen, `FFTBasedCalculator`, `-tags gmp` (`ncw/gmp`), raccourci final `1-mul` sur chemin certifié (`GM-FIBCPU-01`–`03`), calcul distribué multi-GPU/multi-nœuds, indices négafibonacci ($n < 0$), interface TUI propre à `FibCPUGPU` (`cockpit/` tient ce rôle), mode serveur/daemon et images Docker.
- **Gouvernance IA hors périmètre** : substitution d'un oracle mathématique déterministe par un jugement LLM ; franchissement autonome d'une *One-Way Door* sans validation humaine ; accumulation de règles correctives en prose dans `CONTEXT.md` ou de `//nolint` / `@ts-ignore` / commentaires-alibis (`IA-R5`).

---

## 11. Pièges techniques vérifiés (Dossiers `01`..`09`) et registre des risques (`R01`–`R16`)

### 11.1 Pièges techniques vérifiés empiriquement sur cet hôte

1. **`asyncEngineCount = 1` sur RTX 5080 Laptop (`01`)** : H2D et D2H se partagent une enveloppe unique de `28,65 Go/s` (pas de full-duplex `57 Go/s`), bien que l'overlap DMA+calcul atteigne `85,5 %`.
2. **Renversement PoC-3 `B* = 43,5 Go/s` (`05`)** : le débit réel `sm_120` (`160,9 G-papillons/s`) rend `C(ii-b)` double-tamponné (`5,09 s`) plus rapide que `C(i)` (`5,78 s`) sur PCIe Gen 5 ×8 (`28,65 Go/s`).
3. **Montgomery `p_j > 2^{63}` (`05`)** : $T + m\cdot p_j$ peut franchir $2^{128}$ d'un bit (`c128 ∈ {0, 1}`), imposant la capture `addc.u64` + réduction conditionnelle `+ eps_j` (`0` erreur sur `100k` paires).
4. **Piège `F(93)` / `F(94)` en `uint64` (`05` PoC-4)** : `F(93) < 2^64` mais `F(94) > 2^64 - 1` ; calculer `L(93) = 2F(94) - F(93)` en `uint64` déborde silencieusement → calculer `(F(n-1), F(n))` en `u64` et `L(n) = F(n) + 2F(n-1)` en multi-précision.
5. **Déduplication de $p_1$ dans les `39` `FORBIDDEN_PRIMES` (`05`)** : $p_1$ est déjà à l'indice `[0]` des 36 premiers `FibGPU` ; l'union avec `{p2, p3, 10^9+7}` donne exactement `39` premiers distincts.
6. **Topologie hybride `8P+16E` (`01`, `03`, `04`)** : les 16 E-cores ont `32 Kio` L1d (imposant `S = 1 024` limbes = `16 Kio`/paire, battant `S = 2 048`) et un wavefront rigide 1 thread/vague se fait cadencer par un E-core (`3 243` vs `4 036 t/s` en blocs dynamiques).
7. **Unité Windows `Get-Volume` & `G:` Google Drive (`01`)** : `C:` dispose de **`515,6 Gio` (`553,6 Go`)** libres (PowerShell affiche `Gio` en disant `GB`) ; **`G:` est un montage virtuel Google Drive `FAT32`** à proscrire.
8. **Page cache `pwrite` vs `O_DIRECT` sous WSL2 `31,03 Gio` (`04` PoC-2)** : l'éviction bufferisée consomme `+1 024 Mio` de page cache par `Gio` écrit (risque OOM) alors qu'`O_DIRECT` maintient `Δ Cached = +0,0 Mio` et `5,24–5,49 Go/s` concurrents ; `ftruncate` est requis après le dernier bloc aligné `4 Kio` (`06`).
9. **Dilemme TMD `sci-stream` `P = 34` et `"FIBS"` v1 (`03`, `06` PoC-5)** : une mantisse binaire `u128` provoque `~5,9M` collisions TMD à `P = 34` ; la mise à l'échelle décimale `Q64.64`/`Q116.76` + `BF256` (`L_anchor = 65 536`) + repli `BF512` et le stockage de mantisses décimales déjà arrondies dans `"FIBS"` v1 éliminent tout double arrondi.
10. **Cécité aux permutations de `XOR`/`SUM` (`06` PoC-6C)** : `swap(F(1000), F(1001))` laisse `xor64` et `sum64` inchangés ; `indexed_mix_xor64` (`splitmix64(k ^ splitmix64(val_k))`) bascule `37/64` bits.
11. **Parc Colab CPU hétérogène sans AVX-512 ni `SHA-NI` garanti (`07` PoC-7)** : `0/6` VMs ont AVX-512 et `Intel Xeon Broadwell-EP` n'a pas `sha_ni` (`SIGILL` si `-msha` statique) ; le WAN plafonne à `2,42 Mo/s` upload / `4,16 Mo/s` download avec pics proxy jusqu'à `42 s`.
12. **PowerShell 5.1 & discipline IA (`FibGPU` + `04`)** : zéro `&&`/`||`/`$IsWindows`/`Set-Content -Encoding UTF8` (BOM+CRLF), `[Console]::OutputEncoding = UTF8` avant capture `wsl`, et zéro `go run` dans `contracts/` (`IA-R2`).
13. **Initialisation CUDA WSL2 `150–255 ms` (`08` PoC-8A)** : sous WSL2, le surcoût fixe du contexte CUDA fait perdre le GPU face à `fibcpugpu-cpu` jusqu'à `100M` (`7,3×` plus rapide sur CPU à `10M`), imposant de relever `--engine auto` (`calc`/`list`) de `10M` à **`100M`**.
14. **Réveil prématuré `a² ‖ c²` et paradoxe `1-mul` (`08` PoC-8B)** : descendre le seuil de parallélisme externe à `128` limbes ralentit `F(100K)` de **`2,21×`** sur `24` cœurs (plancher normatif `512` limbes / `32 768` bits), et le raccourci final `1-mul` ralentit `F(1M)` de **`+10,9 %`** en sérialisant un produit Toom-3 là où `a² ‖ c²` tournent sur 2 P-cores.
15. **Pièges Colab GPU mesurés (`09`, `876e576`)** : (a) `T4` standard n'offre que **`12 Gio` RAM hôte** (`< 20,72 Gio` requis à `100B` → `--high-mem` obligatoire dès `N > 10B`) tandis que `L4` ignore `--high-mem` (`52 Gio` fixe) et `G4`/`H100` le rejettent ; (b) une valeur/casse non reconnue dans `colab new --gpu` **retombe silencieusement sur `A100` (`13,10 CU/h`)** (normalisation stricte `lower → UPPER` obligatoire) ; (c) le grand livre `colab usage` consolide le solde avec plusieurs dizaines de secondes de latence post-`stop` (coupe-circuit chronomètre mur interne requis) ; (d) une paire roulante `range` à `100B` pèse **`16,164 Gio > 15,92 Gio` (`RTX 5080`)**, débloquant un gain majeur uniquement sur GPU `>= 22,5 Gio` (`L4`/`A100`/`H100`).
16. **Concurrence Colab & image logicielle (`09`, `876e576`)** : plafond dur plateforme = **`1` GPU Colab actif simultané** (`HTTP 503` au-delà ; concurrence mixte `1` GPU + `K` CPU à valider en `T19` avec gestion propre de `HTTP 503`) ; les VM GPU Colab tournent actuellement sur **Ubuntu `24.04.4` / `glibc 2.39` / CUDA `13.0` / pilote `580.82.07`** (fatbinary précompilé par défaut économisant `~50,2 s` / `+0,18 CU` sur `A100`, `--remote-build` en repli automatique si dérive future vers `CUDA 12.x`/`glibc 2.35`).

### 11.2 Registre des risques (`R01`–`R16`)

| ID | Risque | Parade déterministe normative |
|---|---|---|
| **`R01`** | OOM noyau sous WSL2 par défaut (`31,03 Gio`) à `100B` | Politique adaptative `"spill-odirect"` (`20,72 Gio` pic, `Δ Cached = +0,0 Mio`, validé PoC-2) + garde pré-vol `< 23 Gio → exit 4` recommandant `.wslconfig memory=52GB`. |
| **`R02`** | OOM VRAM sur GPU `< 12,5 Gio` libres ou `n > 100B` | Aiguillage unifié 6 sous-paliers sur `V_budget = min(0,92·free, free-1 Gio)` : `C(0-direct)` `>= 40,0`, `C(0-kara)` `[35,0, 40,0)`, `C(i)+` `[15,5, 35,0)`, `C(ii-b)` `[12,5, 15,5)`, `C(i)` `[10,8, 12,5)`, `C(iii)` Bailey `<= 2,2 Gio` VRAM. |
| **`R03`** | Dégradation PCIe ou contention DMA `asyncEngineCount = 1` | `C(ii-b)` double-tamponné actif par défaut (`85,5 %` d'overlap calcul/DMA), dominant `C(i)` sur tout bus `< 43,5 Go/s` ; `C(0)` Full-VRAM supprime le PCIe sur `A100`/`H100`. |
| **`R04`** | Corruption silencieuse NTT / CRT / retenue / queue acyclique | Sentinelle GPU `k_check_tail_zero` obligatoire (`exit 3`), contrôle `top_limb` pré-`COMMIT`, protocole `< 2 Ko` (`8` premiers hors `39` `FORBIDDEN_PRIMES`, $P_{\text{miss}} \le 1{,}60\times 10^{-72}$), parité `GMP mpn_sqr` saturé `0xffffffffffffffff`. |
| **`R05`** | Exposition d'un fichier `"FIBC"`/`"FIBS"`/`"FIBM"` tronqué ou non prouvé | Écriture dans `.fibcpugpu-<pid>-<rand>.tmp`, `ftruncate` + `fsync`, `os.Rename` **uniquement post-`PROOF`**, suppression `.tmp` sur erreur/`SIGINT`/`EPIPE`. |
| **`R06`** | Saturation NVMe `C:` (`553,6 Go`) ou écriture sur `G:` (Google Drive FAT32) | Garde pré-vol `D_req` sans débordement `u64` (`R_safe = max(10 %, 4 Gio)`), cap `10 Go` sur `range`/`stride` sans `--force-large`, rejet dur `FAT32`/`G:`, `--format digest` par défaut sur `stream`. |
| **`R07`** | Dérive d'arrondi TMD en `sci-stream` (`P = 1..34`) sur `100B` | `Q64.64` (`42` bits garde) / `Q116.76` (`52` bits garde) + `BigFloat<4>` (`L_anchor = 65 536`) + garde d'intervalle + repli exact `BigFloat<8>` (`512` bits), prouvé `0` écart sur `214 244` chaînes. |
| **`R08`** | Permutation ou perte d'ordre en réduction parallèle `stream` | Triplet canonique `{xor64, sum64, indexed_mix_xor64}` vérifié 7-voies CPU ≡ GPU et prouvé invariant N-voies sur 4 piliers (`GM-COLAB-11`), sensible aux permutations (`37/64` bits). |
| **`R09`** | `SIGILL` sur Xeon Broadwell-EP (`sha_ni = 0`) ou CPUs sans AVX-512 | Compilation unique `-march=haswell -mavx2 -mbmi2 -madx` sans `-msha` statique ni `-mavx512*`, dispatch CPUID dynamique `SHA-NI`. |
| **`R10`** | Fuite CU, fallback silencieux `A100`, latence grand livre ou sessions orphelines (`J5`) | Défaut `local` (`0 CU`), `TestZeroCULocalPaths` + `NoColabTPU`, normalisation `lower→UPPER`, `ClusterGuard` pré-`new` + `Close()` `WithoutCancel(30s)` + `StopAll` 2 passes `[?]`, budgets par profil (`GM-COLAB-12`) + coupe-circuit chronomètre mur interne, gestion propre `HTTP 503` mixte, `sessions_leaked == 0`. |
| **`R11`** | Étranglement WAN (`+7,60 CU` sur `A100` pour `8,68 Go`), pic proxy (`42 s`) ou dérive image Colab CUDA (`J5`) | Rejets statiques `exit 2` (`range`/`stride --format bin`, exports fichiers `stream`, `.fibc > 256 Mio` sans `--allow-wan-export`), preuve `< 2 Ko`, fatbinary par défaut + repli `--remote-build` (`os.OpenRoot`, cache SHA-256) sur dérive `glibc`/`CUDA`, file *pull-queue* sans attente bloquante. |
| **`R12`** | Régression ou fuite d'imports dans le monorepo (`FibCPU`/`FibGPU`/`tests`/`cockpit`) | `MonorepoIsolation`, `NoNeighborInternalImports`, `arch_test.go` (`10/11` → `11/12`), intégration `J4` exclusivement en boîte noire. |
| **`R13`** | Faux vert ou tests tautologiques (`IA-R3`) | Revue indépendante *Builder ≠ Grader* en contexte vierge sur chaque jalon/audit, oracles externes déterministes (`FibCPU`, `FibGPU`, `GMP`, Binet 250 déc.). |
| **`R14`** | Échec en usage réel malgré tests unitaires verts (`IA-R2`) | `contracts/feature_map.md` (`FM-01`..`FM-32`) + `.agents/skills/fibcpugpu-verify/SKILL.md` rejoués sur binaire compilé (`0` `go run`). |
| **`R15`** | Franchissement non autorisé d'une *One-Way Door* (`IA-R4`) | Blocages durs mécanisés (§ 8.1) + approbation humaine préalable sur contrats, ADR, `J5` Colab et Git destructif. |
| **`R16`** | Empilement de prose ou suppressions de lint (`IA-R5`) | `11` invariants mécanisés dans `internal/invariants_test.go`, boucle *Correction → Check* rouge → vert, `NoUnjustifiedNolint`, `CONTEXT.md` borné à l'index minimal. |

---

## 12. Matrice de traçabilité et historique des révisions

### 12.1 Matrice de traçabilité complète (`O1`–`O7` → `A1`–`A10` → `IA-R1`–`IA-R5` → `FM-01`–`FM-32` → `T01`–`T19`)

Chaque objectif (`O1`–`O7`), critère (`A1`–`A10`), règle IA (`IA-R1`–`IA-R5`), décision (`52` `GM-*`), parcours (`FM-01`–`FM-32`) et ticket (`T01`–`T19`) est relié sans orphelin :

| Objectif | Critères | Règles IA dominantes | Parcours `Feature Map` | Tickets primaires | Tickets de soutien |
|---|---|---|---|---|---|
| **`O1`** Exact local `1B..100B` (`C3`, RAM `O_DIRECT`, `C2`, `C(0)` `J5`) | `A4`, `A5`, `A10` | `IA-R1`, `IA-R3`, `IA-R4`, `IA-R5` | `FM-07`, `FM-16`–`FM-20`, `FM-23`, `FM-31` | `T08`, `T09`, `T10`, `T12`, `T17` | `T03`, `T04`, `T13` |
| **`O2`** `Milestone DAG` (`C4`) & ordre/doublons | `A6` | `IA-R1`, `IA-R2`, `IA-R3` | `FM-21`, `FM-22`, `FM-24` | `T11`, `T13` | `T03`, `T09`, `T18` |
| **`O3`** Listes exactes `P2a` (`range` `L1-Tiled`/HBM, `stride` $Q^\Delta$) | `A2`, `A10` | `IA-R1`, `IA-R2`, `IA-R4`, `IA-R5` | `FM-06`, `FM-08`, `FM-09`, `FM-10`, `FM-32` | `T04`, `T05` | `T03`, `T18` |
| **`O4`** Streaming `P2b` `0..100B` en $O(1)$ (`sci`/`mod`, 4 piliers `digest`) | `A3`, `A10` | `IA-R1`, `IA-R2`, `IA-R3`, `IA-R5` | `FM-11`–`FM-15`, `FM-32` | `T06`, `T07` | `T02`, `T03`, `T18` |
| **`O5`** Exactitude `< 2 Ko`, `39` premiers, `"FIBC"`/`"FIBS"`/`"FIBM"`, 3-hash | `A3`, `A4`, `A5`, `A6` | `IA-R1`, `IA-R3`, `IA-R4`, `IA-R5` | `FM-05`, `FM-12`, `FM-14`, `FM-16`, `FM-19`, `FM-22` | `T02`, `T03`, `T06`, `T08`, `T09` | `T07`, `T11`, `T12`, `T17` |
| **`O6`** Socle Go `0-dep`, isolation, `tests/`, `cockpit/`, `J5` 4 piliers Colab CPU+GPU | `A1`, `A7`, `A8`, `A10` | `IA-R1`, `IA-R2`, `IA-R4`, `IA-R5` | `FM-01`–`FM-04`, `FM-25`–`FM-32` | `T01`, `T14`, `T15`, `T16`, `T17`, `T18`, `T19` | `T02`, `T03` |
| **`O7`** Discipline de vérification IA (`IA-R1`–`IA-R5`) | `A9` *(transversal `A1`–`A10`)* | `IA-R1`, `IA-R2`, `IA-R3`, `IA-R4`, `IA-R5` | `FM-01`–`FM-32` *(rejeu intégral)* | `T01`, `T10`, `T13`, `T15`, `T19` | `T02`–`T09`, `T11`, `T12`, `T14`, `T16`–`T18` |

### 12.2 Historique des révisions

| Version | Date | Changements |
|---|---|---|
| `1.0` | 2026-12-12 | Spécification normative initiale complète pour lancement du développement : consolidation de `ANALYSE_SOLUTIONS_CANDIDATES.md` (`C3 + C4 + C5`) et des `7` dossiers techniques & PoCs (`01`–`07`), clôture sans ambiguïté des `42` décisions `/grill-me` (`GM-SYS-01`–`12`, `GM-EXACT-01`–`12`, `GM-STREAM-01`–`10`, `GM-COLAB-01`–`08`), recalibration sur les mesures réelles PoC-1..PoC-7 (socle C++20 unifié, éviction `O_DIRECT` `20,72 Gio`, `sm_120` `160,9 G-papillons/s` → `C(ii-b)` vainqueur à `5,09 s` / `8,53 s` DAG, `sci-stream` `0/214 244` divergences, formats `"FIBC"`/`"FIBS"`/`"FIBM"` v1, IPC `protocol_version = 3` `< 2 Ko`, `39` `FORBIDDEN_PRIMES`, digest 3-hash, jalon opt-in `J5` Colab CPU `0` AVX-512), *Feature Map* `FM-01`–`FM-30`, gouvernance `IA-R1`–`IA-R5` et tickets `T01`–`T18`. |
| `1.1` | 2026-12-13 | **Intégration de l'audit `FibCPU` et de `PoC-8` ([Dossier 08](dossiers/08-audit-algorithmes-fibcpu.md)) & renommage `FibAlgo/` → `FibCPUGPU/`** : renommage du répertoire et des identifiants du projet en `FibCPUGPU` (`fibcpugpu`, `fibcpugpu-cpu`, `fibcpugpu-cuda`, `FIBCPUGPU_BIN`) ; clôture de `6` nouvelles décisions **`GM-FIBCPU-01`–`06`** portant le registre à **`48` décisions closes** (`0` option ouverte), matrice explicite `REPRENDRE / ADAPTER / ÉCARTER` (§ 2.2), chaîne adaptative C++20 `SB → KA (32/48) → Toom-3 (384/512, +7,6–9,3 %) → NTT 4-step 3×64b (8 192 limbes 24T / 32 768 1T)`, vol de travail `parallelSteal` (`+16,3–32,3 %` sur `8P+16E`), fenêtrage `a² ‖ c²` `[512, 8 192)` limbes, `isFibSymMatrix` + `TransformCache REV-14` (`<= 512 Mio`, `+22,5–24,9 %` sur `stride` $Q^\Delta$), `localFFTCache` DAG, `BumpAllocator`/arène C++20, relèvement de `--engine auto` (`calc`/`list`) à **`100M`**, encadrement honnête `C2` (`~82,5 s` AVX2 / `~160–220 s` rad-4 Mont / `~376 s` brut), interdiction du raccourci `1-mul` final sur chemin certifié, options `--calibrate [--profile PATH]` (ABBA 3 tours) dans `fibcpugpu bench` (`T13`), `4` en-têtes `engines/common/` ajoutés, enrichissement `T04`/`T05`/`T09`/`T11`/`T13` et `2` pièges vérifiés en § 11.1 — **aucune rupture de contrat ni du DAG Go `10/11` → `11/12` ni de la bijection § 12.1**. |
| `1.2` | 2026-12-13 | **Intégration des 4 piliers (`CPU local + GPU local + CPU Google Colab + GPU Google Colab`, [Dossier 09](dossiers/09-colab-gpu-et-orchestration-4-piliers.md))** : mise à jour de `GM-COLAB-01`–`08` et clôture de `4` nouvelles décisions **`GM-COLAB-09`–`12`** portant le registre à **`52` décisions closes** (`0` option ouverte) ; palier **`C(0)` Full-VRAM** (`C(0-direct)` `38,89 Gio`, `C(0-kara)` `33,89 Gio`, aiguillage unifié 6 sous-paliers + `250B` `3·2^30` `58,7 Gio` in-VRAM `A100/H100 80G` sans Bailey) ; déploiement CUDA Colab 2 niveaux (**fatbinary précompilé par défaut** sur `Ubuntu 24.04.4 / glibc 2.39 / CUDA 13.0` `[MESURÉ]`, `--remote-build` en opt-in/repli) ; grammaire CLI fermée `--target <local\|colab\|hybrid>` (`--accelerator <cpu\|t4\|l4\|a100\|h100\|g4\|auto>` normalisé `lower→UPPER`, `--colab-gpu`, `--colab-cpu-workers`, budgets `--max-cu` recalibrés sur `A100 = 13,10 CU/h` / `L4 ≈ 3,09 CU/h` + coupe-circuit chronomètre mur interne) ; orchestration 4 piliers (§ 3.7 : double certif `calc` `< 2 Ko`, lots `M >= 6`, `range [100B..100B+W]` HBM `L4`/`A100`/`H100` où `16,164 > 15,92 Gio` RTX 5080, file *pull-queue* + invariance 3-hash N-voies) ; remplacement de `NoColabGPUOrTPU` par **`NoColabTPU`** + `TestZeroCULocalPaths` (`colab` et `hybrid`) ; extension `J5` à `4` tickets (`T16`–`T19`, `19` tickets total) et **`32` parcours `FM-01`–`FM-32`** (`check-colab-gpu-smoke.sh` `<= 0,15 CU`) — **défaut `--target local` (`0 CU`) et DAG Go `10/11` → `11/12` strictement préservés**. |

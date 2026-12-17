# Dossier 07 — PoC-7 Google Colab CPU (`standard` vs `--high-mem`), co-exécution hybride et décisions `/grill-me` (`GM-COLAB-01`–`GM-COLAB-08`)

> **Projet `FibCPUGPU`** · Auteur : `colab-cpu` · **Portée** : évaluation empirique en conditions réelles des runtimes **CPU uniquement** sur Google Colab (**zéro GPU**, **zéro TPU**), comparaison objective contre l'hôte local (`Core Ultra 9 275HX` 24T + `RTX 5080 Laptop 15,92 Gio`, `0 CU`) et arbitrage normatif initial `GM-COLAB-01` à `GM-COLAB-08` pour [`docs/adr/0001-architecture.md`](../docs/adr/0001-architecture.md) *(rapport historique `PoC-7` CPU seul ; pour les amendements GPU Colab, 4 piliers et tickets `J5` `T16`–`T19`, [Dossier 09](09-colab-gpu-et-orchestration-4-piliers.md) § 5 prime sur le § 6 ci-dessous)*.
>
> **Ancrages & références auditées (lecture seule)** : [Analyse des solutions candidates](../ANALYSE_SOLUTIONS_CANDIDATES.md) · [Dossier 01 — Infrastructure](01-infrastructure-et-baselines.md) · [Dossier 02 — Exact `100B`](02-algorithmes-exacts-100b.md) · [Dossier 03 — Listes & streaming](03-listes-contigues-et-streaming.md) · [Dossier 04 — PoC socle & contrats](04-poc-architecture-et-contrats.md) · [Dossier 05 — PoC CUDA & DAG](05-poc-cuda-3p64-et-dag.md) · [Dossier 06 — PoC streaming & formats](06-poc-streaming-sci-et-formats.md) · [Guide Colab `FibGPU`](../../FibGPU/docs/colab-antigravity-setup.md) · [Smoke Colab `FibGPU`](../../FibGPU/scripts/check-colab-smoke.sh) · [`SessionGuard`](../../FibGPU/internal/colab/guard.go) · [`TestZeroCULocalPaths`](../../cockpit/internal/invariants_test.go#L242-L367).
>
> **Discipline épistémique stricte** : **`[MESURÉ PoC]`** = relevé direct des sondes A, B et C exécutées sur Google Colab CPU et sur l'hôte local avec le même binaire C++20 ; **`[MESURÉ]`** = mesure certifiée des dossiers `01`–`06` ; **`[VÉRIFIÉ]`** = concordance bit-à-bit / XOR / SHA-256 ou audit du code source ; **`[PROJETÉ]`** = extrapolation analytique ancrée sur les mesures physiques. Toutes les unités distinguent strictement SI (`Ko`, `Mo`, `Go`, `10^3`) et IEC (`Kio`, `Mio`, `Gio`, `2^10`).

---

## 1. Synthèse exécutive, bilan CU et registre `GM-COLAB-01`–`GM-COLAB-08`

### 1.1 Bilan comptable Google Colab et preuve `0` orphelin `[MESURÉ PoC]` `[VÉRIFIÉ]`

Toutes les sondes ont utilisé **`google-colab-cli 0.8.1`** via `--auth=adc` (`4/4` scopes ADC vérifiés par `fibgpu colab doctor --json`), un fichier d'état isolé `--config /tmp/fibcpugpu_poc_colab_cfg_*.json` et un gestionnaire `trap 'colab --auth=adc --config "$CFG" stop -s <name> >/dev/null 2>&1 || true' EXIT INT TERM` sur **6 allocations CPU exclusivement** (`1` `standard` + `5` `--high-mem`, **0 GPU**, **0 TPU**) :

| Indicateur d'audit | Valeur mesurée | Commande de preuve |
|---|---:|---|
| **`cu_before`** (solde initial) | **`3 790,34 CU`** | `fibgpu colab usage --json` (avant Sonde A1) |
| **`cu_after`** (solde final) | **`3 790,33 CU`** | `fibgpu colab usage --json` (après Sonde B) |
| **`cu_delta` (grand livre Colab)** | **`0,01 CU`** | `max(0, 3 790,34 - 3 790,33)` (intégrale théorique `~0,018 CU` sur `6` VMs ; budget visé `< 0,03 CU`, plafond `< 0,15 CU`) |
| **Sessions actives / orphelines `[?]`** | **`sessions: []` (`0`)** | `fibgpu colab status --json` (`active_assignments: 0`, `cu_rate_per_hour: 0`) |
| **Résidus temporaires** | **`0` fichier** | `/tmp/fibcpugpu_poc_colab_*` et `$env:TEMP\fibcpugpu_poc_colab_*` supprimés |

### 1.2 Découvertes empiriques majeures (`PoC-7`) `[MESURÉ PoC]`

1. **Zéro AVX-512 sur l'ensemble du parc CPU Colab testé (`0/6` allocations)** : `5/6` VMs (`1` `standard` + `4` `--high-mem`) sont des **`AMD EPYC 7B12`** (Zen 2, `2,25 GHz`, sans AVX-512, avec `AVX2`/`BMI2`/`ADX`/`SHA-NI`) et `1/6` (`--high-mem`, `m-hm-ass1a0`) est un **`Intel Xeon @ 2,20 GHz`** (Broadwell-EP famille 6 modèle 79, sans AVX-512 **et sans `SHA-NI`**). Toute hypothèse d'accélération AVX-512 `8×u64` sur CPU Colab est **réfutée empiriquement**.
2. **Haute capacité RAM exploitable (`49,66–49,68 Gio` disponibles)** : `--high-mem` CPU (`0,26 CU/h`, `4` cœurs physiques / `8` vCPUs) absorbe confortablement le pic **`28,80 Gio`** de `F(100B)` (`C2` NTT 3×64 bits séquentiel) avec **`+20,86 Gio` de marge** (`0` spill disque) ; en revanche `standard` (`0,08 CU/h`, `1` cœur / `2` vCPUs, `11,79 Gio` disponibles) est plafonné à **`<= 10B`**.
3. **Concurrence multi-sessions CPU confirmée jusqu'à `K = 3` (`PASS`)** : Google Colab autorise **`K = 2`** (`0,52 CU/h`) et **`K = 3`** (`0,78 CU/h`, `24` vCPUs / `153 Gio` RAM agrégés) sessions CPU `--high-mem` simultanées actives sur ce compte (démarrage à froid `~3,6 s`/VM).
4. **Mur WAN et gigue intercontinentale** : le proxy SSH-over-WebSocket plafonne à **`2,416 Mo/s` upload** et **`4,155 Mo/s` download** (`32 Mio` incompressibles, `SHA-256 PASS`), avec une latence SSH non-PTY de `1,77 s` (US-East) à `3,62 s` (Asie Sud-Est) et un **pic proxy mesuré de `42,04 s`** (`ass1a0`). Rapatrier `F(100B)` (`8,678 Go` `"FIBC"` v1) prendrait **`34,8 min` (`+0,151 CU`)**, contre **`< 0,3 ms`** de transfert utile pour la preuve `< 2 Ko` (`1 063 o`).
5. **Domination absolue du portable local (`0 CU`)** : la `RTX 5080` locale (`160,9 G` en $2N\log_2 N$, soit `80,45 G-papillons/s` radix-2) surclasse `1` VM CPU Colab High-RAM (`0,434 G-papillons/s` radix-2) d'un facteur **`185,5×`** en NTT, **`35,4×`** en `mod 2^64` (`36,4 ms` vs `1,29 s` + `12,7 s` overhead) et **`217,0×`** en `sci u192` binaire (`479,7 ms` vs `104,1 s` + `12,7 s`). Même le CPU local `Core Ultra 9 275HX` (24T) surclasse `1` VM Colab High-RAM de **`2,93×` en NTT**, **`3,34×` en Garner 192b**, **`5,22×–5,96×` en `L1-Tiled`** et **`5,78×` en `sci u192`**.

### 1.3 Registre des 8 décisions `/grill-me` tranchées (`GM-COLAB-01`–`GM-COLAB-08`)

| ID | Sujet | Décision normative définitive (`ADR-0001`) | Fondement |
|---|---|---|---|
| **`GM-COLAB-01`** | Défaut `0 CU` & isolation AST | **`--target local` (`0 CU`) est l'unique défaut immuable.** Tout code Colab (jalon `J5`) est isolé dans la feuille pure `internal/colab` (`allowedImports = nil`), verrouillée par `TestZeroCULocalPaths` (`SEC-CU-01`) et `ErrColabForbidden` dans `tests/`. | § 5.1, § 6.1 |
| **`GM-COLAB-02`** | ISA cible & formes CPU Colab | Binaire `fibcpugpu-cpu` compilé en **`-march=haswell -mavx2 -mbmi2 -madx`** (identique à `GM-SYS-01`), **sans `-msha` statique ni `-mavx512*`** ; dispatch CPUID dynamique pour `SHA-NI` (absent sur Xeon Broadwell-EP). `standard` (`12,67 Gio`) borné à `N <= 10B` ; `--high-mem` (`50,99 Gio`) obligatoire pour `N > 10B`. | Sonde A (§ 2) |
| **`GM-COLAB-03`** | `P1` exact `1B..100B` sur Colab | **Retenu en opt-in ciblé** uniquement pour (1) **repli autonome sans GPU 16 Go / 32+ Gio RAM** (`F(100B)` en `~4,0 min` / `~0,018 CU` projeté `C2` dans `49,7 Gio`) et (2) **oracle indépendant distant à preuve `< 2 Ko`** (`--format none\|sci`, zéro téléchargement des `8,68 Go`). Jamais recommandé face à une RTX 5080 locale. | Sonde C (§ 4.2, § 5.1) |
| **`GM-COLAB-04`** | `P1` `Milestone DAG` (`C4`) | **Zéro délestage DAG depuis un hôte RTX 5080** : le DAG `{1B,10B,50B,100B}` local (`8,53 s` calcul+PCIe / `10,94 s` spill `posix_fallocate`) termine **avant** `T_setup = 12,7 s` d'une seule VM Colab. Sur hôte CPU-seul, délestage rentable uniquement sur branches indépendantes sans transfert d'état (`T_local > 40 s`, ex. lots $\ge 2$ jalons $\ge 50\text{B}$). | Sonde C (§ 5.2) |
| **`GM-COLAB-05`** | `P2a` `range`/`stride` & mur WAN | **Rejet statique (`exit 2`) de `--target colab` avec `--format bin` (`"FIBC"` v1)** sur `range`/`stride` (plafonné à `0,048 t/s` à `1B` par les `4,16 Mo/s` WAN). Sharding distribué `Local + K <= 3` CPU High-RAM autorisé **uniquement en `--format sci\|digest`** au-delà de $W_{\min}$ (`>= 175k` termes à `1B`, `>= 20,5k–41,5k` à `10B`, `>= 2 450` à `100B`, graines calculées sur place sans upload WAN). | Sondes B/C (§ 3, § 4.1, § 5.3) |
| **`GM-COLAB-06`** | `P2b` `stream 0..100B` en $O(1)$ | **Rejet statique (`exit 2`) des exports fichiers** (`sci`, `sci-bin`, `mod`) sous `--target colab`. Sur `0..100B`, la RTX 5080 (`36,4 ms` `mod` / `480 ms` `sci u192` / `3,10 s` `P=34`) bat `K = 3` VM Colab de **`30×` à `360×`**. Seul `--format digest` reste toléré en mode audit/hôte ultra-léger. | Sonde C (§ 4.2, § 5.1, § 6.3) |
| **`GM-COLAB-07`** | Contrat CLI `--target colab` & `SessionGuard` | Opt-in strict `--target colab --accelerator cpu [--high-mem] [--workers 1..3] [--max-cu F] [--colab-config P] [--allow-wan-export] [--keep]`. **Zéro GPU/TPU Colab dans `FibCPUGPU` (`exit 2`).** `SessionGuard`/`ClusterGuard` armé **avant** `colab new`, `Close()` sous `context.WithoutCancel` (`30 s`), `--keep` autorisé uniquement pour `K = 1` (interdit si `K > 1` → `exit 2`), pré-vol `cu_balance >= max_cu` (`exit 4`). | § 6.1–6.4 |
| **`GM-COLAB-08`** | Feuille de route (`J5` opt-in) | **`J0`–`J4` demeurent 100 % locaux (`0 CU`, `10` paquets / `11` arêtes `GM-SYS-09`).** L'option `--target colab` constitue un **jalon autonome `J5` (`T16`–`T18`)** ajoutant la feuille unique `internal/colab` (`11` paquets / `12` arêtes), hors suite `tests/` (`0 CU`), et derrière confirmation explicite `one-way door` (`SEC-CU-01`) dans `cockpit/`. | § 6.5 |

---

## 2. Sonde A — Profil matériel, ISA et tarification exacts des VM CPU Google Colab `[MESURÉ PoC]`

### 2.1 Comparaison directe `standard` vs `--high-mem` (SKU 1 Intel et SKU 2 AMD) vs hôte local

Les sondes A1 (`poc-cpu-std`), A2 (`poc-cpu-hm`), C (`poc-cpu-hm2`) et le recensement parallèle B (`poc-conc-1..3`) ont sondé **6 allocations CPU** distinctes via `colab --auth=adc ssh -s <name> -- ... </dev/null` :

| Caractéristique | Local (`Core Ultra 9 275HX`, `0 CU`) `[MESURÉ]` | Colab CPU `standard` (`m-s-use4c2`) `[MESURÉ PoC]` | Colab CPU `--high-mem` SKU 1 (`m-hm-ass1a0`) `[MESURÉ PoC]` | Colab CPU `--high-mem` SKU 2 (`m-hm-ase1a0` + 3× Sonde B) `[MESURÉ PoC]` |
|---|---|---|---|---|
| **Modèle CPU exact** | `Intel Core Ultra 9 275HX` (`Arrow Lake-HX`) | **`AMD EPYC 7B12`** (Zen 2, fam. 23 mod. 49) | **`Intel Xeon CPU @ 2.20GHz`** (Broadwell-EP, fam. 6 mod. 79) | **`AMD EPYC 7B12`** (Zen 2, fam. 23 mod. 49) |
| **Cœurs physiques / vCPUs (`nproc`)** | `24` (`8P + 16E`) / `24` (sans SMT) | **`1` cœur / `2` vCPUs** (`SMT ×2`) | **`4` cœurs / `8` vCPUs** (`HT ×2`) | **`4` cœurs / `8` vCPUs** (`SMT ×2`) |
| **Fréquence nominale (`/proc/cpuinfo`)** | Turbo P/E (`~4,5–5,4 GHz`) | `2 250,0 MHz` (`2,25 GHz`) | `2 200,0 MHz` (`2,20 GHz`) | `2 250,0 MHz` (`2,25 GHz`) |
| **Caches L1d / L2 / L3** | `8×48 + 16×32 Kio` / `40 Mio` / `36 Mio` | `1×32 Kio` / `1×512 Kio` / `16 Mio` | `4×32 Kio` (`128 Kio`) / `4×256 Kio` (`1 Mio`) / **`55 Mio`** | `4×32 Kio` (`128 Kio`) / `4×512 Kio` (`2 Mio`) / `16 Mio` |
| **Drapeaux AVX-512** (`f/dq/bw/vl/ifma/cd/vnni`) | **Tous `0`** | **Tous `0`** | **Tous `0`** | **Tous `0`** |
| **Drapeaux `avx2`, `fma`, `bmi2`, `adx`** | **Tous `1`** | **Tous `1`** | **Tous `1`** | **Tous `1`** |
| **Drapeau `sha_ni` (SHA-256 matériel)** | **`1`** | **`1`** | **`0` (ABSENT !)** | **`1`** |
| **`MemTotal` (octets / Gio / Go)** | `63,38 Gio` Win (`31,03 Gio` WSL2 déf.) | `13 605 818 368 o` (**`12,67 Gio`** / `13,61 Go`) | `54 750 384 128 o` (**`50,99 Gio`** / `54,75 Go`) | `54 750 392 320 o` (**`50,99 Gio`** / `54,75 Go`) |
| **`MemAvailable` (octets / Gio)** | `~29,4 Gio` WSL2 déf. / `~52 Gio` `.wslconfig` | `12 654 800 896 o` (**`11,79 Gio`**) | `53 348 651 008 o` (**`49,68 Gio`**) | `53 324 587 008 o` (**`49,66 Gio`**) |
| **Swap / Disque `/tmp` (`/content`)** | `0` / `515,6 Gio` libres (`C:`) | `0` / `231 152 Mio` libres (`225,73 Gio`, `overlay`) | `0` / `231 152 Mio` libres (`225,73 Gio`, `overlay`) | `0` / `231 152 Mio` libres (`225,73 Gio`, `overlay`) |
| **OS / `g++` / `glibc`** | Ubuntu `24.04.5` / `g++ 13.3.0` / `glibc 2.39` | Ubuntu `24.04.5` (`6.6.159+`) / `g++ 13.3.0` / `glibc 2.39` | Ubuntu `24.04.5` (`6.6.159+`) / `g++ 13.3.0` / `glibc 2.39` | Ubuntu `24.04.5` (`6.6.159+`) / `g++ 13.3.0` / `glibc 2.39` |
| **Tarif réel Colab (`colab usage`)** | **`0,00 CU/h`** | **`0,08 CU/h`** | **`0,26 CU/h`** | **`0,26 CU/h`** |
| **Temps `colab new` (à froid)** | `0 s` | **`3,549 s`** | **`3,651 s`** | **`3,610 s`** |

### 2.2 Enseignements d'ingénierie de la Sonde A (`GM-COLAB-02`)

1. **Incompatibilité ABI évitée (`SIGILL`)** : la présence avérée de `Intel Xeon Broadwell-EP` (`sha_ni = 0`) à côté d'`AMD EPYC 7B12` (`sha_ni = 1`) dans le même pool `--high-mem` interdit toute compilation statique avec `-msha` ou `-march=native` depuis l'hôte Arrow Lake. Le socle `GM-SYS-01` (`-march=haswell -mavx2 -mbmi2 -madx`, Ubuntu `24.04.5` + `glibc 2.39` identiques à Colab !) est **binaire-compatible à 100 %** sans recompilation distante, à condition de garder `SHA-NI` derrière un test CPUID dynamique (`__builtin_cpu_supports("sha")`).
2. **Absence vérifiée d'AVX-512 (`0/6` VMs)** : l'hypothèse d'une accélération `AVX-512` `8×u64` sur Colab CPU est écartée ; le chemin vectoriel `AVX2` (`4×u64`) de `fibcpugpu-cpu` constitue le plafond ISA réel sur les deux plateformes.
3. **Capacité mémoire `100B` en tout-RAM** : avec `49,66–49,68 Gio` de `MemAvailable` contre un pic exact de `28,80 Gio` pour `C2` à `F(100B)`, `--high-mem` passe `50B` (`14,4 Gio`) et `100B` (`28,8 Gio`) sans éviction disque. À l'inverse, `standard` (`11,79 Gio` libres) échoue au-delà de `10B` (`~2,9 Gio` pic `C2`, `50B` requiert `14,4 Gio`).

---

## 3. Sonde B — Quota de concurrence multi-sessions CPU Google Colab `[MESURÉ PoC]`

La Sonde B a alloué séquentiellement `K = 1`, `K = 2` puis `K = 3` sessions CPU `--high-mem` simultanées (chacune protégée par `trap`), vérifié l'état serveur via `colab sessions` et `colab usage`, exécuté une sonde SSH parallèle simultanée sur les `3` VMs, puis libéré l'intégralité des sessions en **`21,17 s` mur total** :

| Niveau $K$ | Commande | Code retour | `active_assignments` | `cu_rate_per_hour` | Endpoints actifs & CPU vérifiés en parallèle |
|---:|---|---:|---:|---:|---|
| **`K = 1`** | `colab --auth=adc new -s poc-conc-1 --high-mem` | **`0` (PASS)** | `1` | `0,26 CU/h` | `m-hm-usc1c0-1wxnqsdgmftgo` (`AMD EPYC 7B12`, `8` vCPUs, `avx512f=0`) |
| **`K = 2`** | `colab --auth=adc new -s poc-conc-2 --high-mem` | **`0` (PASS)** | `2` | **`0,52 CU/h`** | `+ m-hm-use1d0-yhf3hexfxtmu` (`AMD EPYC 7B12`, `8` vCPUs, `avx512f=0`) |
| **`K = 3`** | `colab --auth=adc new -s poc-conc-3 --high-mem` | **`0` (PASS)** | `3` | **`0,78 CU/h`** | `+ m-hm-ass1b0-uo9ukt11w8rb` (`AMD EPYC 7B12`, `8` vCPUs, `avx512f=0`) |

**Constatations opérationnelles `[MESURÉ PoC]`** :
- Le quota CPU `--high-mem` de ce compte Colab autorise **au moins `K = 3` VMs simultanées** (`24` vCPUs / `12` cœurs physiques / `153,0 Gio` RAM agrégés à `0,78 CU/h`), sans erreur HTTP `400`/`429`.
- **Dispersion géographique automatique** : Google Colab a réparti les `3` VMs sur `3` régions distinctes (`usc1c0` US-Central, `use1d0` US-East, `ass1b0` Asia-South), expliquant la variance de latence SSH mesurée en Sonde C et imposant un ordonnancement tolérant la gigue réseau (`K_max = 3` comme plafond normatif pour `FibCPUGPU`, sans chercher à pousser au-delà afin de contenir le risque CU et la dispersion régionale).

---

## 4. Sonde C — Latences WAN, débit SSH `32 Mio` et micro-benchmark Fibonacci C++20 `[MESURÉ PoC]`

### 4.1 Provisioning, latence SSH non-PTY et bande passante WAN (`32 Mio`) `[MESURÉ PoC]`

Les mesures réseau ont été réalisées via `colab --auth=adc ssh -s <name> -- ... </dev/null` (flux brut non-PTY) avec un bloc de **`32 Mio` = `33 554 432` octets** aléatoires (`/dev/urandom`, entropie maximale identique aux trames `"FIBC"` v1 incompressibles), vérifié par `sha256sum` à chaque extrémité :

| Métrique réseau / déploiement | Valeur mesurée `[MESURÉ PoC]` | Détails & vérification `[VÉRIFIÉ]` |
|---|---:|---|
| **Allocation à froid `colab new`** (`standard` / `--high-mem`) | **`3,549 s`** / **`3,610–3,651 s`** | 3 mesures concordantes (`use4c2`, `ass1a0`, `ase1a0`) |
| **Latence 1 commande SSH non-PTY (`true </dev/null`)** | **`1,773 s`** (`use4c2`) · **`3,623 s`** méd. (`ase1a0`) · **`4,05–4,96 s`** (`ass1a0`) | `ase1a0` 3× : `3,824 / 3,623 / 3,424 s` ; **pic proxy observé : `42,044 s`** sur `ass1a0` |
| **Upload `15 Ko` source + compile `g++ -O3 -march=native`** | **`8,740 s`** | Inclut 1 aller-retour SSH (`~3,6 s`) + compilation C++20 (`~5,1 s`) |
| **Déploiement estimé binaire précompilé `~40 Ko`** (`C++20`) | **`~4,5 s`** `[PROJETÉ]` | 1 sonde SHA-256 + 1 flux atomique (`EnsureBinaryDeployed`), vs `8,74 s` compile |
| **WAN Upload SSH (`32 Mio` = `33,554 Mo`)** | **`2,416 Mo/s`** SI (**`2,304 Mio/s`**) | Durée `13,886 s`, **`SHA_MATCH = True`** (`m-hm-ase1a0`) |
| **WAN Download SSH (`32 Mio` = `33,554 Mo`)** | **`4,155 Mo/s`** SI (**`3,963 Mio/s`**) | Durée `8,075 s`, **`SHA_MATCH = True`** (`m-hm-ase1a0`) |
| **Arrêt `colab stop -s <name>`** | **`0,965 s`** | Libération confirmée par `fibgpu colab status --json` (`sessions: []`) |
| **Surcoût fixe total d'une VM (`T_setup` nominal)** | **`~12,7 s`** (`~17 s` avec compile) | `3,63 s` (`new`) + `4,5 s` (`deploy`) + `3,62 s` (`ssh`) + `0,97 s` (`stop`) |

**Conséquence directe du mur WAN (`4,155 Mo/s` download, `2,416 Mo/s` upload)** `[VÉRIFIÉ / PROJETÉ]` :
- Télécharger `F(1B)` (`86,78 Mo`) exige **`20,9 s`** (`0,048 termes/s`) ; `F(10B)` (`867,8 Mo`) exige **`3,48 min` (`208,9 s`)** ; `F(50B)` (`4,339 Go`) exige **`17,40 min` (`1 044 s`)** ; `F(100B)` (`8,678 Go`) exige **`34,81 min` (`2 088,6 s`, `+0,151 CU` d'attente réseau seule !)** ; les `4` jalons (`13,972 Go`) exigeraient **`56,0 min`**.
- Téléverser une paire d'état $(F(100\text{B}), F(100\text{B}+1))$ (`17,356 Go`) vers Colab prendrait **`2,00 heures` (`7 184 s`)** à `2,416 Mo/s`.
- À l'opposé, la preuve *commit-then-challenge* `protocol_version = 3` mesurée dans PoC-4 ([`05-poc-cuda-3p64-et-dag.md`](05-poc-cuda-3p64-et-dag.md)) pèse **`1 063 octets` (`< 2 Ko`)**, soit **`0,26 ms`** de charge utile réseau.

### 4.2 Débits Fibonacci mesurés sur VM CPU Colab High-RAM vs Hôte local `[MESURÉ PoC]`

Le **même code C++20** (compilé `g++ -std=c++20 -O3 -march=native -pthread`, `SELFTESTS=PASS` : `50 000` paires `mulmod` sur `p1` Goldilocks + `p2`/`p3` Montgomery 64b `c_128`-safe, parité bit-à-bit `L1-Tiled`, `4 096` tests Garner 192b, aller-retour NTT 4-step `p1`/`p2`/`p3`, ancre `BigFloat<4>` à `1B`) a été exécuté en local (`Core Ultra 9 275HX` 24T, `14,93 s`) et sur la VM Colab High-RAM (`AMD EPYC 7B12` 4C/8T `50,99 Gio`, `22,31 s` de calcul pur). Tous les checksums NTT et digests XOR Mode 3 coïncident **au bit près** entre les deux machines `[VÉRIFIÉ]` :

| Micro-benchmark Fibonacci (même binaire C++20) | Colab High-RAM `EPYC 7B12` (`4C/8T`) `[MESURÉ PoC]` | Local `Ultra 9 275HX` (`24T`, même binaire) `[MESURÉ PoC]` | Référence locale optimisée (`01`/`03`/`05`/`06`) `[MESURÉ]` | Ratio Local / 1 VM Colab |
|---|---:|---:|---:|---:|
| **DRAM hors cache `add 3× u64` (`768 Mio`)** | `20,51` (1T) / **`49,64 Go/s`** (8T) | `23,67` (1T) / `57,01 Go/s` (24T) | `89,42 Go/s` DDR5 (24T `adcq`) | `1,15×` (`1,80×` pic DDR5) |
| **`L1-Tiled` `1B` (`10,85M` limbes) — Naïf 1T / all-T** | `103,65` / `324,64 t/s` (`84,52 Go/s`) | `93,22` / `294,62 t/s` (`76,70 Go/s`) | `77,3` / `290,4 t/s` (`75,60 Go/s`) | `0,91×` (DDR4 serveur solide) |
| **`L1-Tiled` `1B` `S=1024, K=256` — 1T** | **`169,72 t/s`** (`44,19 Go/s` log.) | `291,46 t/s` (`75,88 Go/s` log.) | `303,1 t/s` (`78,91 Go/s`) | `1,72×` (`1,79×` D03) |
| **`L1-Tiled` `1B` `S=1024, K=256` — all-T** | **`674,81 t/s`** (`175,68 Go/s` log., `0,92 Go/s` DRAM, **`2,08×`** vs naïf 8T) | **`3 523,34 t/s`** (`917,27 Go/s` log., `4,78 Go/s` DRAM) | **`4 023,7 t/s`** (`1 047,5 Go/s` log., `5,46 Go/s` DRAM) | **`5,22×`** (**`5,96×`** D03) |
| **`L1-Tiled` `1B` `S=2048, K=256` — all-T** | `664,89 t/s` (`173,10 Go/s`) | `3 484,72 t/s` (`907,21 Go/s`) | `3 881,2 t/s` (`1 010,4 Go/s`) | `S=1024` gagne aussi sur Colab |
| **`Garner CRT 192b` + retenue 2 passes (`128 Mio`/rés.)** | **`72,41 ms`** · **`7,414 Go/s`** (4×) · **`0,232 Glimbs/s`** | `21,65 ms` · `24,80 Go/s` · `0,775 Glimbs/s` | `14,96 ms` · `35,93 Go/s` · `1,12 Glimbs/s` (PoC-1) | **`3,34×`** (`4,85×` PoC-1) |
| **`NTT 4-step` 64b `N = 2^22` (`32 Mio`) `p1 / p2 / p3`** | `0,401 / 0,425 / 0,436` (moy. `0,421 G-bfly/s`) | `1,220 / 1,242 / 0,441`\* | — | `~2,9×` (`p1`/`p2`) |
| **`NTT 4-step` 64b `N = 2^24` (`128 Mio`, hors L3) `p1 / p2 / p3`** | `468 / 460 / 464 ms` · **`0,430 / 0,438 / 0,433`** (moy. **`0,434 G-bfly/s`** radix-2\*\*) | `144 / 167 / 167 ms` · `1,396 / 1,208 / 1,206` (moy. **`1,270 G-bfly/s`** radix-2) | **RTX 5080** : **`80,45 G-bfly/s`** radix-2 (`160,9 G` en `2N log2 N`, D05) | **`2,93×`** CPU / **`185,5×`** GPU |
| **Mode 3 `mod 2^64` `0..1B`** (Scalaire / **AVX2**) | `53,84 ms` (`18,57 G/s`) / **`10,49 ms` (`95,37 G/s`)** | `14,64 ms` (`68,3 G/s`) / `3,72 ms` (`268,9 G/s`) | **RTX 5080** : **`0,41 ms`** (`2 465,7 G/s`, D03) | `2,82×` CPU / **`25,9×`** GPU |
| **Mode 3 `mod 2^64` `0..10B`** (Scalaire / **AVX2**) | `620,4 ms` (`16,12 G/s`) / **`129,14 ms` (`77,44 G/s`)** | `114,2 ms` (`87,5 G/s`) / `33,09 ms` (`302,2 G/s`) | **RTX 5080** : **`3,51 ms`** (`2 847,3 G/s`, D03) | `3,90×` CPU / **`36,8×`** GPU |
| **Mode 3 `mod 2^64` `AVX-512` `8×u64`** | **Indisponible (`avx512f = 0`)** | Indisponible (`avx512f = 0`) | N/A | N/A |
| **Mode 3 `sci u192` binaire `0..1B`** (`BF256`, `L=2^18`) | **`1 040,97 ms`** (**`0,961 Gterms/s`**) | `180,14 ms` (`5,55 Gterms/s`) | CPU 24T `6,59 G/s` · **RTX 5080** **`5,53 ms`** (`180,9 G/s`, D03) | **`5,78×`** CPU / **`188,2×`** GPU |

*\*Note : la pointe ponctuelle `104,5 ms` sur `p3` `N=2^22` en local reflète un ordonnancement P/E WSL2 transitoire ; à `N=2^24` (`128 Mio`), `p2` et `p3` convergent à l'identique (`166,6` vs `167,0 ms`).*
*\*\*Convention d'unités vérifiée : dans notre micro-benchmark, une transformée avant radix-2 compte $\frac{1}{2} N \log_2 N$ papillons (`1` aller-retour fwd+inv = $N \log_2 N$). Dans [`05-poc-cuda-3p64-et-dag.md`](05-poc-cuda-3p64-et-dag.md) § 1.4, le débit GPU `160,9 G` rapporte $2 N \log_2 N / t$, soit exactement `2×` le compte de papillons radix-2 (`80,45 G-papillons/s` radix-2). Le ratio `80,45 / 0,434 = 185,5×` (équivalent à `160,9 / 0,867`) compare donc strictement la même grandeur.*
*Digests XOR vérifiés bit-à-bit identiques entre Colab High-RAM et local `[VÉRIFIÉ]` : `mod64(0..1B) = 0x3842418d9a953901`, `mod64(0..10B) = 0xc204ba592349d501`, `sci192(0..1B) = 0x9aaae6d7e4a1ff21`.*

### 4.3 Projections `F(1B)`, `F(10B)`, `F(50B)` et `F(100B)` sur `1` VM CPU Colab High-RAM `[PROJETÉ]`

Deux bornes explicites et honnêtes encadrent les temps de calcul exact Takahashi 3×64 bits (radices `{2,3,5}`, pic RAM **`28,80 Gio`** dans **`49,66 Gio`** disponibles en High-RAM) :
- **Borne optimisée `C2` calibrée** : mise à l'échelle du moteur `C2` local (`0,6 s` / `7,4 s` / `40,1 s` / `82,5 s`, [`ANALYSE_SOLUTIONS_CANDIDATES.md`](../ANALYSE_SOLUTIONS_CANDIDATES.md) § 4.2, qui utilise radix-4/8 + AVX2) par le ratio NTT mesuré **`2,93×`** (`1,270 / 0,434 G-papillons/s`) entre les deux CPUs.
- **Borne haute brute `PoC-7` scalaire** : application directe de la somme exacte de papillons radix-2 Takahashi ($6\sum N_{\text{fft}}\log_2 N_{\text{fft}}$) et des limbes Garner ($4\sum L$) aux débits bruts non vectorisés du micro-benchmark (`0,434 G-bfly/s`, `0,232 Glimbs/s`).

| Palier | Papillons radix-2 3p (`G`) `[VÉRIFIÉ]` | Limbes Garner (`G`) | Pic RAM `C2` (vs `49,7 Gio` High-RAM) | Temps `C2` calibré Colab (+`12,7 s` setup) `[PROJETÉ]` | Coût CU `C2` calibré (preuve `< 2 Ko`) | Borne brute `PoC-7` scalaire (`CU`) `[PROJETÉ]` | + Téléchargement WAN `"FIBC"` (`4,16 Mo/s`) `[PROJETÉ]` |
|---|---:|---:|---:|---:|---:|---:|---:|
| **`1B`** | `3,4 G` | `0,04 G` | `0,29 Gio` (`standard` OK) | **`1,8 s`** (`14,5 s` mur) | `0,0010 CU` | `8,1 s` (`0,0015 CU`) | `+20,9 s` (`86,8 Mo`, `+0,0015 CU`) |
| **`10B`** | `39,1 G` | `0,43 G` | `2,88 Gio` (`standard` OK) | **`21,7 s`** (`34,4 s` mur) | `0,0025 CU` | `92,1 s` (`0,0076 CU`) | `+208,9 s` / `3,5 min` (`867,8 Mo`, `+0,0151 CU`) |
| **`50B`** | `228,1 G` | `2,17 G` | `14,40 Gio` (**`--high-mem` requis**) | **`117,4 s`** (`1,96 min`, `130 s` mur) | **`0,0094 CU`** | `535,3 s` / `8,9 min` (`0,0396 CU`) | `+1 044 s` / `17,4 min` (`4,34 Go`, `+0,0754 CU`) |
| **`100B`** | `472,3 G` | `4,34 G` | **`28,80 Gio`** (**`+20,9 Gio` marge**) | **`241,6 s`** (`4,03 min`, `254 s` mur) | **`0,0184 CU`** | `1 107,7 s` / `18,5 min` (`0,0809 CU`) | **`+2 089 s` / `34,8 min`** (`8,68 Go`, **`+0,1508 CU`**) |

*(Remarque : le coût de téléchargement WAN de `F(100B)` seul — **`0,1508 CU`** en `34,8 min` — est **`8,2×` plus élevé que le coût de calcul complet de `F(100B)` (`0,0184 CU`)** ! Cela scelle la séparation normative entre oracle à preuve `< 2 Ko` et export WAN `"FIBC"`.)*

---

## 5. Arbitrage normatif comparatif sur les 4 régimes (`GM-COLAB-03` à `GM-COLAB-06`)

### 5.1 Tableau comparatif global : Local (`0 CU`) vs `1` VM Colab High-RAM vs Grappe `K = 3` Colab + Local

| Régime & charge de référence | Portable local (`RTX 5080 + Ultra 9 24T`, **`0 CU`**) | `1` VM CPU Colab `--high-mem` (`8` vCPUs, `51 Gio`, `0,26 CU/h`) | Grappe `K = 3` CPU Colab High-RAM + Local (`0,78 CU/h` Colab) | Verdict normatif |
|---|---|---|---|---|
| **`P1` Exact `F(100B)` isolé** (preuve `< 2 Ko`, sans download `8,68 Go`) | **`8,38 s`** `C(ii-b)` RAM (`50B→100B`: `5,09 s` ; `~10,8 s` `spill-odirect`) `[PROJETÉ D05]` (`82,5 s` CPU `C2`) | **`~4,0 min`** (`254 s` mur `C2`, `0,018 CU` ; `18,5 min` brut) `[PROJETÉ]` | Aucun gain sur 1 seul indice (le parallélisme inter-VM ne divise pas 1 NTT unique) | **Local `0 CU` vainqueur absolu** (`29×`–`132×`). Colab retenu uniquement comme **repli sans GPU/RAM** et **oracle distant `< 2 Ko`** (`GM-COLAB-03`). |
| **`P1` `Milestone DAG` `{1B,10B,50B,100B}`** (`13,97 Go` `"FIBC"` v1) | **`8,53 s`** calcul+PCIe (`10,94 s` spill, **`11–15 s` wall**) `[PROJETÉ D05]` | `~260 s` calcul seul (preuve `< 2 Ko`) · `~60 min` si download `13,97 Go` | **Contre-productif** sur hôte RTX 5080 (`T_setup = 12,7 s > 8,53 s` local !) | **Zéro délestage DAG avec RTX 5080.** Rentable uniquement sur hôte CPU-seul pour lots indépendants `> 40 s` (`GM-COLAB-04`). |
| **`P2a` `range [A..B]` à `1B`** (`--format sci\|digest`, `L1-Tiled`) | **`4 024 t/s`** (`3 523 t/s` binaire PoC-7) `[MESURÉ]` | **`674,8 t/s`** (+`14,5 s` setup+seed) `[MESURÉ PoC]` | **`6 048 t/s` (`+50,3 %`)** dès **`W >= 175 000`** termes (`~43 s` local) `[PROJETÉ]` | **Sharding rentable** au-delà de $W_{\min}$ en `sci\|digest` uniquement (`GM-COLAB-05`). |
| **`P2a` `range [A..B]` à `100B`** (`--format sci\|digest`, `L1-Tiled`) | `~6,0 t/s` (`2` tuiles, `34,7 Go` RAM) `[PROJETÉ D03]` | `~3,39 t/s` (`2` tuiles, `34,7 Go` dans `49,7 Gio`, +`254 s` setup+seed) | **`~16,2 t/s` (`+169,7 %`)** dès **`W >= 2 450`** termes (`~6,7 min` local) `[PROJETÉ]` | **Gain net sur fenêtres massives `100B` en `sci\|digest`** (RAM agrégée `149 Gio`). |
| **`P2a` `range`/`stride` `--format bin` (`"FIBC"` v1)** | **`24,7 t/s`** à `1B` (`2,14 Go/s` NVMe) `[MESURÉ]` | **`0,048 t/s`** à `1B` (`4,16 Mo/s` WAN, **`515×` pire** que NVMe !) | Étranglé par le même lien WAN (`~4,16 Mo/s` agrégés client) | **Rejet statique normatif (`exit 2`)** sous `--target colab` (`GM-COLAB-05`). |
| **`P2b` `stream 0..100B` `mod 2^64`** (`--format digest`) | **`36,43 ms`** GPU (`310,3 ms` CPU 24T) `[MESURÉ]` | `1,29 s` + `12,7 s` = **`14,0 s`** (`384×` plus lent GPU) `[PROJETÉ]` | `0,43 s` + `12,7 s` = **`13,1 s`** (`360×` plus lent GPU) `[PROJETÉ]` | **Local `0 CU` imbattable.** Colab sans intérêt face au local (`GM-COLAB-06`). |
| **`P2b` `stream 0..100B` `sci u192` / `P=34`** (`--format digest`) | **`479,7 ms`** bin / **`3,10 s`** `P=34` GPU (`15,2 s` / `41,8 s` CPU 24T) `[MESURÉ]` | `104,1 s` + `12,7 s` = **`116,8 s`** bin / `~254 s` `P=34` `[PROJETÉ]` | `34,7 s` + `12,7 s` = **`47,4 s`** bin / `~93 s` `P=34` (`30×`–`99×` plus lent GPU) | **Local `0 CU` imbattable** ; export fichier `0..100B` (`41–53 h` WAN) **rejeté `exit 2`** (`GM-COLAB-06`). |

### 5.2 Détail du seuil de rentabilité `Milestone DAG` (`GM-COLAB-04`)

Soit $T_{\text{setup}} \approx 12{,}7\text{ s}$ le surcoût fixe mesuré d'une VM Colab High-RAM (`3,63 s` provision + `4,5 s` déploiement binaire + `3,62 s` handshake SSH + `0,97 s` arrêt) :
1. **Impossibilité de transférer un état intermédiaire géant** : dans un DAG connecté (`1B → 5B → 10B → 50B → 100B`), téléverser la paire $(F(10\text{B}), L(10\text{B}))$ (`1,736 Go`) à `2,416 Mo/s` coûte **`718 s` (`12,0 min`)**, soit `33×` le temps de recalculer `10B` depuis `0` sur place (`21,7 s`). Un worker Colab ne reçoit donc **jamais** d'état binaire intermédiaire : il reçoit uniquement l'entier `N` (`8` octets) et recalcule son sous-arbre en autonomie.
2. **Hôte local avec RTX 5080 (`C3`)** : le chemin critique complet du DAG `{1B, 10B, 50B, 100B}` dure `8,53 s` calcul+PCIe (`10,94 s` en `spill-odirect` pré-alloué), soit moins que $T_{\text{setup}} = 12{,}7\text{ s}$ seul. Même pour une branche secondaire `10B` (`0,52 s` GPU `C3` [`05`] ; `0,96 s` sur `FibGPU`), l'envoyer sur Colab prendrait `12,7 + 21,7 = 34,4 s` (**`66,2×` plus lent que `C3`**, `35,8×` plus lent que `FibGPU`). Sur un lot massif de $M$ indices `100B` indépendants sans préfixe partagé (`8,38 s` isolé sur RTX 5080 `C(ii-b)`), `K = 3` VMs Colab n'ajoutent que `3 × (8,38 / 241,6) = +10,4 %` au débit de la RTX 5080 pour `0,78 CU/h` — **non retenu**.
3. **Hôte local CPU-seul (sans GPU CUDA)** : face à un CPU local 24T (`C2 = 82,5 s` à `100B`), `K = 3` VMs Colab High-RAM apportent `3 × (82,5 / 241,6) = +102 %` de débit agrégé (facteur `~2,0×`), rentable dès qu'un lot de branches indépendantes sans transfert d'état dépasse `T_local > 3 × T_setup ≈ 40 s` (p. ex. `>= 2` jalons indépendants `>= 50B` en `--format none|sci`).

### 5.3 Détail du sharding `P2a` `range`/`stride` et formule de rentabilité $W_{\min}$ (`GM-COLAB-05`)

En mode `--format sci` ou `--format digest`, la charge utile de sortie vers le client est négligeable (`< 256 o`/shard en `digest`, `< 50 o`/terme en `sci` soit `<= 100 Ko/s` à `2 024 t/s` — `2,4 %` des `4,16 Mo/s` WAN). Le sharding `Local + K` VMs Colab High-RAM devient rentable lorsque :
$$W > W_{\min}(K) = \frac{T_{\text{setup}} + T_{\text{seed,Colab}}(A)}{\frac{1}{R_{\text{local}}} - \frac{1}{R_{\text{local}} + K \cdot R_{\text{Colab}}}}$$

| Palier `[A..B]` | Débit local $R_{\text{local}}$ | Débit `K = 3` Colab (`3 × R_Colab`) | Gain débit combiné | `T_setup + T_seed` | Seuil exact $W_{\min}(K=3)$ `[PROJETÉ]` | Temps local à $W_{\min}$ |
|---|---:|---:|---:|---:|---:|---:|
| **`1B`** (`D03` 24T / `PoC-7`) | `4 024` / `3 523 t/s` | **`+2 024 t/s`** | **`+50,3 %`** / `+57,5 %` | `14,5 s` | **`174 300`** / `140 000` termes | `43,3 s` / `39,7 s` |
| **`10B`** (WSL `31 Gio` / `52 Gio`) | `260` / `402 t/s` | **`+202,4 t/s`** | **`+77,9 %`** / `+50,3 %` | `34,4 s` | **`20 430`** / `41 360` termes | `78,6 s` / `102,8 s` |
| **`100B`** (`2` tuiles local + `3×2` Colab) | `6,0 t/s` | **`+10,18 t/s`** | **`+169,7 %`** | `254,3 s` | **`2 425`** termes | `404,2 s` (`6,7 min`) |

Sur `stride --format digest|sci` en Régime 3 (`Δ >= Δ*_2`), le même principe s'applique lorsque la durée locale dépasse `T_setup + T_seed` et qu'aucun transfert `"FIBC"` v1 n'est demandé. Le digest 3-hash **`{xor64, sum64, indexed_mix_xor64}`** (`GM-STREAM-07`) s'agrège exactement en `O(1)` (`xor` bit à bit, `sum` mod $2^{64}$, `indexed_mix_xor` bit à bit) quel que soit le découpage des `K + 1` shards.

---

## 6. Spécification normative initiale `PoC-7` (`GM-COLAB-01`, `GM-COLAB-07`, `GM-COLAB-08`)

> **Statut historique** : cette section consigne le cadrage initial **CPU seul** issu de `PoC-7` (`T16`–`T18`, rejet GPU/TPU). La spécification normative en vigueur pour `J5` (CPU + GPU `t4|l4|a100|h100|g4`, `--target hybrid` 4 piliers, `T16`–`T19`, invariants incluant `NoColabTPU`, `export.go`, table `--max-cu` recalibrée) est portée par [Dossier 09](09-colab-gpu-et-orchestration-4-piliers.md) § 5 et [`docs/adr/0001-architecture.md`](../docs/adr/0001-architecture.md), qui priment sur le § 6 ci-dessous. Toutes les mesures `[MESURÉ PoC]` des § 1–4 demeurent inchangées et font référence.

### 6.1 Invariant inviolable `0 CU` par défaut et contrat d'isolation (`SEC-CU-01`)

1. **Défaut absolu `--target local`** : toute invocation sans `--target` ou avec `--target local` exécute **exclusivement** le chemin local (`0 CU`, zéro socket sortant, zéro appel `colab` CLI, zéro champ `"colab"` dans `--json`, 100 % rétrocompatible avec `GM-SYS-05`).
2. **Isolation du DAG de paquets Go (`internal/arch_test.go`)** :
   - Sur les jalons **`J0`–`J4`**, le DAG demeure strictement identique à `GM-SYS-09` (**`10` paquets / `11` arêtes / `4` feuilles pures**, zéro paquet `internal/colab`).
   - Sur le jalon opt-in **`J5`**, un **unique paquet feuille `internal/colab`** (`allowedImports["internal/colab"] = nil`) est ajouté, importé exclusivement par `internal/cli` (**`11` paquets / `12` arêtes / `5` feuilles pures**, `0` cycle).
3. **Invariant AST mécanisé `TestZeroCULocalPaths`** (calqué sur [`cockpit/internal/invariants_test.go:244-367`](../../cockpit/internal/invariants_test.go#L244-L367)) : vérifie statiquement que `internal/{dag,fibc,oracle,protocol,sysinfo,bench}` n'importent jamais `internal/colab`, n'exécutent jamais `colab(.exe)` et ne contiennent jamais `--target colab` / `--target=colab`. La suite consolidée `tests/` conserve `ErrColabForbidden` (`0 CU` strict).

### 6.2 Contrat CLI opt-in `--target colab` (`J5`)

```text
Options opt-in Colab (rejetées en exit 2 si --target != colab) :
  --target <local|colab>     Cible d'exécution (défaut : local, 0 CU strict)
  --accelerator <cpu>        Accélérateur Colab autorisé dans FibCPUGPU (uniquement cpu ; GPU/TPU -> exit 2)
  --high-mem                 Demande une VM CPU High-RAM (50,99 Gio, 0,26 CU/h ; obligatoire si N > 10B)
  --workers <1..3>           Nombre de VMs CPU simultanées (défaut : 1 ; plafond dur K_max = 3 -> >3 exit 2)
  --max-cu <float>           Plafond budget CU dur par invocation (défaut : 0.05 si K=1, 0.15 si K>1 ; <=0 exit 2)
  --colab-config PATH        Fichier d'état isolé passé en --config AVANT la sous-commande colab (wslpath -u sous Win)
  --allow-wan-export         Opt-in explicite autorisant le téléchargement WAN d'un FIBC > 256 Mio sur calc/list
  --keep                     Conserve la session après exécution (K = 1 uniquement, désarme SessionGuard ; K > 1 -> exit 2)
```

Sous-commandes d'administration `0 CU` en `J5` (identiques à `FibGPU`, sans création de VM) :
`fibcpugpu colab doctor|status|usage [--colab-config PATH] [--json] [-q]` et `fibcpugpu colab stop-all --yes [--colab-config PATH] [--json]`.

### 6.3 Matrice normative des combinaisons autorisées vs rejetées (`exit 2` / `exit 4`)

| Sous-commande sous `--target colab` | `--format none` / `digest` | `--format sci` | `--format bin` (`"FIBC"` v1) | `--format sci-bin` / `mod` | Contrôle mémoire / CU pré-vol (`exit 4`) |
|---|---|---|---|---|---|
| **`calc`** (`K = 1` seul ; `K > 1` → `exit 2`) | **Autorisé** (oracle `< 2 Ko`, recommandé) | **Autorisé** (preuve `< 2 Ko` + `sci`) | Autorisé si `<= 256 Mio` (`<= 3B`), sinon **rejet `exit 2` sans `--allow-wan-export`** | N/A | `N > 10B` sans `--high-mem` → `exit 4` ; `est_cu > --max-cu` ou `cu_balance < --max-cu` → `exit 4` |
| **`list`** (`K = 1..3` branches indépendantes) | **Autorisé** (preuve `< 2 Ko`/jalon) | **Autorisé** | Autorisé si total `<= 256 Mio`, sinon **rejet `exit 2` sans `--allow-wan-export`** | N/A | Même garde `--high-mem` et `--max-cu` avant `colab new` |
| **`range`** (`K = 1..3`, sharding `Local + K`) | **Autorisé** (`digest` 3-hash `< 256 o`/shard) | **Autorisé** (`<= 100 Ko/s` WAN) | **REJET STATIQUE `exit 2`** (mur WAN `4,16 Mo/s`, `0,048 t/s` à `1B`) | N/A | Avertissement `stderr` si `W < W_min(K)` ; garde `--high-mem` (`10B`/`100B`) et `--max-cu` |
| **`stride`** (`K = 1..3`) | **Autorisé** | **Autorisé** | **REJET STATIQUE `exit 2`** (mur WAN) | N/A | Même garde `--high-mem` et `--max-cu` |
| **`stream`** (`K = 1..3`) | **Autorisé** (`digest` seul, audit/hôte léger) | **REJET STATIQUE `exit 2`** (`> 41 h` WAN) | N/A | **REJET STATIQUE `exit 2`** (`41–53 h` WAN) | Garde `--max-cu` avant `colab new` |
| **`verify` / `doctor` / `bench`** | `verify`/`doctor` : **rejet `exit 2`** (`--target colab` interdit) ; `bench` : autorisé (`K = 1`, `none`) | N/A | N/A | N/A | `fibcpugpu colab doctor` est la voie dédiée `0 CU` |

**Règles transversales rejetées en `exit 2` avant tout appel réseau** :
- Tout drapeau `--accelerator`, `--high-mem`, `--workers`, `--max-cu`, `--colab-config`, `--allow-wan-export`, `--keep` passé avec `--target local` (ou sans `--target`) → **`exit 2`** ;
- Tout `--accelerator` autre que `cpu` (`t4`, `l4`, `a100`, `h100`, `v5e1`, `v6e1`, etc.) → **`exit 2`** (message orientant vers `FibGPU` pour les GPU Colab) ;
- `--workers < 1` ou `--workers > 3`, ou `--keep` avec `--workers > 1` → **`exit 2`** ;
- Toute exécution sur Windows relaie `colab` par invocation directe **`wsl.exe -e <colab_bin>` sans shell** (conforme `SEC-EXEC-01` / `GM-SYS-08` `TestNoShellInjection` : zéro `bash -lc`/`bash -c`/`sh -c` dans le code Go de production ; résolution du binaire `~/.local/bin/colab` et conversion `--colab-config` via appel direct `wsl.exe -e wslpath -u <win_path>`, `--auth=adc` et `--config <wsl_path>` placés **avant** la sous-commande `colab`, `cmd.Stdin = nil` / `os.DevNull` côté Go pour garantir un flux `colab ssh` non-PTY sans redirection shell, `COLAB_CLI_REQUEST_TIMEOUT` passé via `cmd.Env` / `env`, et jamais `--timeout` sur `colab ssh`, conforme [`colab-antigravity-setup.md`](../../FibGPU/docs/colab-antigravity-setup.md) § 6 `EXT-02.3`).

### 6.4 Cycle de vie `SessionGuard` / `ClusterGuard` et garanties zéro orphelin (`GM-COLAB-07`)

1. **Pré-vol `0 CU` obligatoire** : `Client.Whoami` (`4/4` scopes ADC) + `Client.Usage` vérifiant `cu_balance >= --max-cu` et estimation `est_cu(N, K, high_mem) <= --max-cu` (`exit 4` si insuffisant, `0` VM créée).
2. **Armement AVANT allocation (`SessionGuard` / `ClusterGuard`)** : pour chaque worker `i ∈ 1..K`, `NewSessionGuard(ctx, client, "fibcpugpu-"+hex6, armed=!opts.Keep, errOut)` est armé **avant** `colab --auth=adc new` (`--keep` n'est autorisé que pour `K = 1` ; calqué sur [`FibGPU/internal/colab/guard.go:152-165`](../../FibGPU/internal/colab/guard.go#L152-L165)).
3. **Arrêt détaché garanti (`context.WithoutCancel`)** : `ClusterGuard.Close()` exécute les `K` appels `StopSession` en parallèle sous `context.WithTimeout(context.WithoutCancel(parent), 30*time.Second)` (`sync.Once` idempotent), survivant à `SIGINT`/`SIGTERM`, `--timeout`, erreur SSH ou dépassement temps-réel du compteur CU (`elapsed * rate > max_cu`).
4. **Déploiement binaire idempotent sans recompilation** : `EnsureBinaryDeployed` vérifie le SHA-256 de `/tmp/fibcpugpu/fibcpugpu-cpu` et téléverse le binaire C++20 portable (`-march=haswell -mavx2 -mbmi2 -madx`, `~40 Ko`) atomiquement par flux SSH non-PTY (`~4,5 s` vs `8,74 s` de compilation).
5. **Relevé post-vol et bloc JSON opt-in** : après `ClusterGuard.Close()`, l'orchestrateur interroge `Sessions()` + `Usage()` et remplit le bloc optionnel `"colab"` (`omitempty` sous `--target local`) :

```json
"colab": {
  "accelerator": "cpu",
  "high_mem": true,
  "workers": 1,
  "cu_before": 3790.34,
  "cu_after": 3790.33,
  "cu_delta": 0.01,
  "sessions_leaked": 0
}
```

### 6.5 Intégration dans la feuille de route (`J5`, `GM-COLAB-08`)

- **Jalons `J0`–`J4`** : inchangés, **100 % locaux (`0 CU`)** — livrent la pile principale `C3 + C4 + C5`, `tests/` et `cockpit/`.
- **Jalon `J5` (optionnel, post-`J4`) — Support opt-in Google Colab CPU (`T16`–`T18`)** :
  - **`T16`** : paquet feuille `internal/colab` (client CLI `--auth=adc`, `SessionGuard`/`ClusterGuard` `context.WithoutCancel`, `EnsureBinaryDeployed`, `StopAll` orphelins `[?]`, tests unitaires 100 % mockés `0 CU` + `TestZeroCULocalPaths` + mise à jour `arch_test.go` `11` paquets / `12` arêtes).
  - **`T17`** : câblage opt-in `--target colab` dans `internal/cli` (`calc`/`list` oracle `< 2 Ko`, `range`/`stride` sharding `sci|digest` `K <= 3`, `colab doctor|status|usage|stop-all`, rejets statiques `exit 2` sur `bin`/`stream` fichiers et GPU/TPU, garde `--max-cu` `exit 4`).
  - **`T18`** : smoke gate opt-in `scripts/check-colab-cpu-smoke.sh` (non appelé par `check.sh` ni `tests/`, budget `< 0,01 CU`, `F(10^6)` sur Colab CPU `standard` croisé `FibCPU`, preuve `sessions: []` + `cu_delta >= 0`) et exposition opt-in derrière verrou `one-way door` (`SEC-CU-01`) dans `cockpit/`.

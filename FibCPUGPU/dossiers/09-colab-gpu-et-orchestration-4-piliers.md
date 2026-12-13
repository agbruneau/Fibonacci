# Dossier 09 — Google Colab GPU (`T4`/`L4`/`A100`/`H100`/`G4`), palier `C(0)` Full-VRAM et orchestration 4 piliers (`GM-COLAB-01`–`GM-COLAB-12`)

> **Projet `FibCPUGPU`** · Consolidé par `colab-cpu` à partir des audits conjoints `colab-cpu`, `algo-exact`, `algo-stream` et `architect` (`PRD.md` v1.2) · **Coût CU de cette étude : `0,00 CU`** (100 % ancrée sur les campagnes réelles déjà archivées dans le monorepo : campagne multi-GPU `FibGPU` `2,53 CU` + `PoC-7` CPU Colab `0,01 CU` + `PoC-1..8` locaux `0 CU` + inspection `0 CU` de `google-colab-cli 0.8.1`).
>
> **Ancrages & références auditées (lecture seule)** : [PRD `FibCPUGPU` v1.2](../PRD.md) · [Index `FibCPUGPU`](../README.md) · [Analyse des solutions candidates](../ANALYSE_SOLUTIONS_CANDIDATES.md) · [Dossier 01 — Infrastructure](01-infrastructure-et-baselines.md) · [Dossier 02 — Exact `100B`](02-algorithmes-exacts-100b.md) · [Dossier 03 — Listes & streaming](03-listes-contigues-et-streaming.md) · [Dossier 04 — PoC socle & contrats](04-poc-architecture-et-contrats.md) · [Dossier 05 — PoC CUDA `sm_120` & DAG](05-poc-cuda-3p64-et-dag.md) · [Dossier 06 — PoC streaming & formats](06-poc-streaming-sci-et-formats.md) · [Dossier 07 — PoC-7 Colab CPU](07-poc-colab-cpu-et-coexecution.md) *(conservé intact comme rapport historique `PoC-7`)* · [Dossier 08 — Audit `FibCPU` & PoC-8](08-audit-algorithmes-fibcpu.md) · [`FibGPU/README.md`](../../FibGPU/README.md) · [`FibGPU/docs/colab-antigravity-setup.md`](../../FibGPU/docs/colab-antigravity-setup.md) · [`FibGPU/docs/adr/0001-architecture.md`](../../FibGPU/docs/adr/0001-architecture.md) · [`FibGPU/internal/colab/guard.go`](../../FibGPU/internal/colab/guard.go) · [`FibGPU/internal/colab/deploy.go`](../../FibGPU/internal/colab/deploy.go) · [`cockpit/internal/invariants_test.go`](../../cockpit/internal/invariants_test.go) · Audit campagne multi-GPU `FibGPU` archivé en Git (`876e576:FibGPU/docs/audits/audit-et-bench-2026-12.md` § 6–7).
>
> **Discipline épistémique stricte (`IA-R1`, `IA-R3`)** : **`[MESURÉ]`** = mesure directe certifiée du monorepo (hôte local ou campagne multi-GPU Colab `FibGPU` `2,53 CU`) ; **`[MESURÉ PoC]`** = relevé direct des prototypes `PoC-1..8` (incluant `PoC-7` Colab CPU `0,01 CU`) ; **`[VÉRIFIÉ]`** = calcul exact, preuve algébrique ou audit direct du code source / CLI (`0 CU`) ; **`[PROJETÉ]`** = extrapolation analytique explicitement ancrée sur les mesures physiques. Les unités SI (`Ko`, `Mo`, `Go`, $10^3$) et IEC (`Kio`, `Mio`, `Gio`, $2^{10}$) sont strictement distinguées partout.

---

## Synthèse exécutive — 5 constats normatifs clés

L'architecture `FibCPUGPU` v1.2 unifie les **4 piliers d'exécution** pour le calcul de la liste `100B` de Fibonacci — **Pilier 1 (CPU local)**, **Pilier 2 (GPU local `RTX 5080 sm_120`)**, **Pilier 3 (Google Colab CPU `0..3` VMs)** et **Pilier 4 (Google Colab GPU `0..1` VM)** — tout en conservant **`--target local` (`0 CU`) comme unique défaut inviolable** (`SEC-CU-01`) et **`J0`–`J4` 100 % locaux (`0 CU`, `10` paquets / `11` arêtes)**. Cinq faits vérifiés dictent la spécification de `J5` (`T16`–`T19`) :

1. **Image VM Colab GPU alignée `glibc 2.39` / `CUDA 13.0` → fatbinary précompilé par défaut (`[MESURÉ]`)** : contrairement à l'hypothèse `CUDA 12.x / glibc 2.35`, les VM GPU Colab (`T4`, `L4`, `A100`) exécutent **Ubuntu `24.04.4 LTS`, `glibc 2.39`, `g++ 13.3.0`, pilote NVIDIA `580.82.07`, CUDA `13.0` (`nvcc 13.0.88`)**. Le fatbinary local (`--cudart static`, `sm_75..sm_120` + `compute_90`) s'exécute directement sans recompilation, économisant **`~50,2 s`** par démarrage à froid (`~0,18 CU` sur `A100`). `--remote-build` reste indispensable en **opt-in explicite et repli automatique** (poste sans `nvcc` local ou dérive future vers `CUDA 12.x` / `glibc 2.35`).
2. **Tarifs CU/h réels mesurés et consolidation différée du grand livre (`[MESURÉ]`)** : **`A100-SXM4-80GB` consomme `13,10 CU/h`** (`2,03 CU` sur `550 s`, soit près de `2×` les estimations communautaires historiques `~7,5 CU/h`) et **`L4` consomme `~3,09 CU/h` effectifs** (`0,33 CU` sur `~385 s`). Le solde `colab usage` se consolide avec plusieurs dizaines de secondes de latence après `stop`, imposant un **coupe-circuit par chronomètre mur interne** en plus du pré-vol `cu_balance >= --max-cu`.
3. **Palier `C(0)` Full-VRAM et piège RAM `T4` (`[VÉRIFIÉ]` / `[MESURÉ]`)** : `A100 80G` (`80 Gio` VRAM / `167 Gio` RAM hôte `[MESURÉ]`) et `H100 80G` logent `F(100B)` intégralement en VRAM (`C(0-direct)` = **`38,89 Gio`**, `0` transfert PCIe inter-étapes, `~2,86 s` / `~1,59 s` `[PROJETÉ]`) et exécutent `250B` (`58,7 Gio` `C(i)-2buf`) et `500B` (`48,6 Gio` `C(i)`) **sans Bailey**. À l'inverse, `T4` standard n'offre que **`12 Gio` de RAM hôte** (`< 20,72 Gio` requis à `100B`) et **exige `--high-mem` dès `N > 10B`**.
4. **Déblocage physique de `range [100B..100B+W]` et gains 4 piliers honnêtes (`[VÉRIFIÉ]` / `[PROJETÉ]`)** : une paire roulante $(F_{k-1}, F_k)$ à `100B` pèse **`16,164 Gio > 15,92 Gio` (RTX 5080)**, empêchant `range 100B` en VRAM locale. `L4` (`22,5 Gio`, `1` tuile) et `A100`/`H100 80G` (`4` tuiles HBM = `64,65 Gio`) débloquent `range 100B` (`2,95×–3,29×` à `W = 1 000`), `stride 100B` (`2,74×–3,48×` à `M = 100`) et les lots de $M \ge 6$ jalons indépendants (`-16,7 %` à `-45,9 %`). En revanche, sur `stream 0..100B` ou un unique `F(100B)` depuis un poste doté d'une `RTX 5080`, le local seul (`0,41–3,10 s` / `8,53 s`) termine bien avant le boot d'une VM Colab GPU (`25–45 s`) : le mode hybride y sert alors à la **double certification croisée multi-architecture (`< 2 Ko`)**.
5. **Mur WAN amplifié sur GPU (`[VÉRIFIÉ]` / `[PROJETÉ]`)** : rapatrier `F(100B)` (`8,678 Go`) à `4,155 Mo/s` exige **`34,81 min`**, soit **`+0,151 CU`** sur Colab CPU High-RAM, **`+1,79 CU`** sur `L4` et **`+7,60 CU`** sur `A100` (`> 150×` le coût du calcul `C(0)` !). Les rejets statiques `exit 2` (`range`/`stride --format bin`, exports fichiers `stream`, `.fibc > 256 Mio` sans `--allow-wan-export`) et la preuve `< 2 Ko` (`1 063 o`) restent non négociables.

---

## 1. Synthèse des 4 piliers de calcul pour la liste `100B`, tarifs réels et concurrence

### 1.1 Topologie des 4 piliers d'exécution

| Pilier | Matériel de référence | Portée de jalon | Coût CU | Rôle principal dans `FibCPUGPU` |
|---|---|---|---:|---|
| **Pilier 1 — CPU local** | `Intel Core Ultra 9 275HX` (`24T` `8P+16E`, AVX2/BMI2/ADX, `63,38 Gio` DDR5 / `31,03 Gio` WSL2) `[MESURÉ]` | `J0`–`J5` (`--target local`, défaut) | **`0 CU`** | `calc`/`list` `< 100M`, `range` `L1-Tiled` (`4 024 t/s` à `1B`), `stride` 4 régimes, Garner 192b + `O_DIRECT`, repli exact `C2`. |
| **Pilier 2 — GPU local** | `RTX 5080 Laptop` (`sm_120`, `60 SM`, `15,92 Gio` GDDR7, `V_budget = 13,51 Gio`, PCIe `28,65 Go/s`) `[MESURÉ]` | `J1`–`J5` (`--target local`, défaut) | **`0 CU`** | `calc`/`list` `100M..100B` (`C(ii-b)` `5,09 s` / DAG `8,53 s`, `C(iii)` Bailey `250B+`), `stream 0..100B` (`36,4 ms`–`3,10 s`). |
| **Pilier 3 — Colab CPU** | `0..3` VMs `AMD EPYC 7B12` / `Intel Xeon Broadwell-EP` (`8` vCPUs, `50,99 Gio` `--high-mem`, `0` AVX-512) `[MESURÉ PoC]` | `J5` opt-in (`--target colab\|hybrid`) | `0,08` / `0,26 CU/h` (`<= 0,78` à `K=3`) | Repli économique sans GPU local, oracle indépendant `< 2 Ko` (`~0,018 CU` à `100B`), sharding `range`/`stride` `sci\|digest` (`K <= 3`). |
| **Pilier 4 — Colab GPU** | `0..1` VM `T4` (`15 Gio`), `L4` (`22,5 Gio`), `A100` (`80 Gio`), `H100` (`80 Gio`), `G4` (`96 Go`) `[MESURÉ]` / `[PROJETÉ]` | `J5` opt-in (`--target colab\|hybrid`) | `~1,5` à `13,10+ CU/h` | Palier **`C(0)` Full-VRAM** (`0` PCIe), déblocage `range 100B` en HBM (`> 16,16 Gio`), `250B`/`500B` in-VRAM, lots `M >= 6`, double certification multi-architecture `< 2 Ko`. |

### 1.2 Fiche technique consolidée des 6 profils Google Colab

Sources directes : `PoC-7` ([Dossier 07](07-poc-colab-cpu-et-coexecution.md) § 2–3), campagne live `FibGPU` (`876e576:FibGPU/docs/audits/audit-et-bench-2026-12.md` § 6, [`FibGPU/README.md`](../../FibGPU/README.md#L170-L175)), `EXT-02` ([`colab-antigravity-setup.md`](../../FibGPU/docs/colab-antigravity-setup.md#L172-L184)) et `a85b4cb~1:FibGPU/PRD.md` § 3.5 (tarifs comm. historiques).

| Profil Colab (`colab new`) | Statut campagne | Architecture / ISA | VRAM | RAM hôte / vCPUs / swap | Tarif `CU/h` | Perf mesurée `FibGPU 10B` & remarques critiques |
|---|---|---|---|---|---|---|
| **`cpu`** *(standard)* | **PASS** `[MESURÉ PoC]` | `AMD EPYC 7B12`, `0` AVX-512, `sha_ni=1` | — | `12,67 Gio` (`11,79` av.) / `1C/2T` / `0` | **`0,08 CU/h`** `[MESURÉ PoC]` | Cold `3,55 s` ; borné à **`N <= 10B`**. |
| **`cpu --high-mem`** | **PASS** `[MESURÉ PoC]` | `EPYC 7B12` (`4/5`, `sha_ni=1`) + `Xeon Broadwell-EP` (`1/5`, `sha_ni=0`), `0` AVX-512 | — | `50,99 Gio` (`49,66` av.) / `4C/8T` / `0` | **`0,26 CU/h`** `[MESURÉ PoC]` | Cold `3,61–3,65 s` ; **`K = 3` simultané PASS (`0,78 CU/h`)** ; `F(100B)` (`28,80 Gio`) tient en RAM (`~4,0 min` `C2` `[PROJETÉ]`). |
| **`T4`** (`--gpu T4`) | **PASS** `[MESURÉ]` | `Tesla T4` (`sm_75`, FP64 lent) | **`15 360 Mio`** (`15,0 Gio`) | **`12 Gio`** std (`~51 Gio` `--high-mem` `[PROJETÉ]`) / `2` vCPUs / `0` | `~1,07–1,71` `[PROJETÉ]` (`0,17 CU` Stage 1 `[MESURÉ]`) | `cuda-ntt 10B = 3 218,65 ms` (`13,82 s` wall) `[MESURÉ]`. **Piège RAM** : `12 Gio` std `< 20,72 Gio` → **`--high-mem` obligatoire si `N > 10B`**. |
| **`L4`** (`--gpu L4`) | **PASS** `[MESURÉ]` | `NVIDIA L4` (`sm_89`, FP64 `1:64`) | **`23 034 Mio`** (`~22,5 Gio`) | **`52 Gio`** / `12` vCPUs / `0` | **`~3,09 CU/h`** eff. (`0,33 CU / ~385 s` `[MESURÉ]` ; comm. `~1,71` `[PROJETÉ]`) | `cuda-ntt 10B = 1 922,67 ms` (`11,86 s` wall), `cufft = 3 013,56 ms` ; cold `44 s` `[MESURÉ]`. Forme unique (`EXT-02.5` → `--high-mem` ignoré + warning). `52 Gio` couvre `100B` en `"ram"` (`28,8 Gio`). |
| **`A100`** (`--gpu A100 --high-mem`) | **PASS** `[MESURÉ]` | `A100-SXM4-80GB` (`sm_80`, **FP64 `1:2`**) | **`81 920 Mio`** (`80,0 Gio`) | **`167 Gio`** (`83,5 Gio` sur variante 40G `[PROJETÉ]`) / `12` vCPUs / `0` | **`13,10 CU/h`** live (`2,03 CU / 550 s` = `13,29` eff. `[MESURÉ]` ; comm. `~7,5` obsolète) | `cuda-cufft` natif `10B = 780,55 ms` (`10,63 s` wall), `cuda-ntt = 944,78 ms` (`10,70 s` wall) `[MESURÉ]`. Ouvre **`C(0-direct)`** (`100B`) et **`C(i)-2buf`** (`250B`) / **`C(i)`** (`500B` dans `167 Gio` RAM). |
| **`G4`** (`--gpu G4`) | **Indispo (`0,00 CU`)** `[MESURÉ]` | `sm_120` (RTX PRO 6000 `96 Go` `[PROJETÉ]`) | Non alloué (`HTTP 503`) | **Rejet immédiat si `--high-mem`** `[MESURÉ]` | `~8,71–8,90` `[PROJETÉ]` | Cubin `sm_120` + `compute_90` supportés ; accepté en CLI opt-in mais **jamais** sélectionné par `auto`. |
| **`H100`** (`--gpu H100`) | **Indispo (`0,00 CU`)** `[MESURÉ]` | `sm_90` (`80 Gio` HBM3 `[PROJETÉ]`) | Non alloué (`HTTP 503`) | **Rejet immédiat si `--high-mem`** (`~167 Gio` std `[PROJETÉ]`) | `~18,05+` `[PROJETÉ]` *(potentiellement `> 20` vu dérive `A100`)* | Cubin `sm_90` + `compute_90` supportés ; accepté en CLI opt-in mais **jamais** sélectionné par `auto`. |

### 1.3 Concurrence réelle, facturation différée et contrat `google-colab-cli 0.8.1`

- **Concurrence GPU vs CPU (`[MESURÉ]`)** :
  - **GPU Colab : plafond dur compte = `1` GPU actif simultané** : tant que `fibgpu-a100` détenait l'unique slot (`active_assignments = 1`, `13,10 CU/h`), les demandes concurrentes `L4`, `G4` et `H100` ont toutes reçu **`HTTP 503`** (sans code `429`), puis `L4` s'est alloué au 1er essai (`44 s`) sitôt `A100` libéré (`876e576` § 6.1).
  - **CPU Colab : `K = 3` VMs `--high-mem` simultanées PASS** (`0,78 CU/h`, `24` vCPUs / `153 Gio` RAM agrégés, réparties sur `usc1c0`, `use1d0`, `ass1b0`, [Dossier 07](07-poc-colab-cpu-et-coexecution.md#L78-L91)).
  - **Concurrence mixte `1` GPU + `K` CPU simultanés (`--target hybrid` 4 piliers)** : **non testée empiriquement** `[PROJETÉ — validation dédiée en T19]`. `ClusterGuard` doit traiter proprement tout `HTTP 503` sur les workers CPU additionnels (repli explicite sur les workers effectivement alloués ou sortie propre `exit 4` avec `0` session orpheline).
- **Consolidation différée du grand livre `colab usage` (`[MESURÉ]`)** : après `colab stop`, le solde `colab usage` converge avec plusieurs dizaines de secondes de retard (ex. `A100` : `3 792,70 → 3 791,75` immédiatement après `stop`, puis `3 790,67` au relevé suivant = `2,03 CU` réels, `876e576` § 6.4). En conséquence, le garde-fou `--max-cu` combine : (1) pré-vol `cu_balance >= max_cu && est_cu <= max_cu` (`exit 4`) et (2) **coupe-circuit temps réel par chronomètre mur interne** `elapsed × max(cu_rate_per_hour, profile_rate) / 3600 >= max_cu → ClusterGuard.Close() + exit 5`.
- **Contrat CLI `google-colab-cli 0.8.1` (`[VÉRIFIÉ]` à `0 CU` via `colab --help` / `colab new --help` + `EXT-02.1..02.7`)** :
  - Drapeaux globaux obligatoirement **avant** la sous-commande : `--auth=adc`, `--config <PATH>` (`EXT-02.2`).
  - `colab new` : `-s|--session <str>`, `--gpu <T4|L4|G4|H100|A100>`, `--tpu <V5E1|V6E1>` (**banni par `NoColabTPU`**), `--high-mem`.
  - **Piège critique de repli silencieux vers `A100` (`[VÉRIFIÉ]`)** : une valeur `--gpu` inconnue (ou de casse non conforme) retombe silencieusement sur **`A100` (`13,10 CU/h`)** côté `google-colab-cli`. `internal/colab` applique une liste blanche fermée + conversion stricte `lower → UPPER` (`t4→T4`, `l4→L4`, `a100→A100`, `h100→H100`, `g4→G4`).
  - **Politique `--high-mem` par accélérateur (`[VÉRIFIÉ]` / `[MESURÉ]`)** : `HIGH_MEM_ONLY_ACCELERATORS = {L4, V5E1, V6E1}` (`EXT-02.5`) et rejet immédiat backend sur `G4`/`H100` (`876e576` § 6.1) → ne **jamais** passer `--high-mem` à `colab new` pour `l4`, `g4` ou `h100` (avertissement `stderr` si fourni par l'utilisateur) ; le passer **obligatoirement** pour `a100` (`80 Gio` VRAM / `167 Gio` RAM) et pour `cpu`/`t4` lorsque `N > 10B` ou `--high-mem` explicite.
  - **Garde-fous `EXT-02.3..02.7`** : jamais `--timeout` sur `colab ssh` (`COLAB_CLI_REQUEST_TIMEOUT` via env), `classifyExitZeroStderrAuth` sur `sessions`/`status` (`exit 0` sans ADC sur store vide), `StopAll` en 2 passes pour purger les orphelins `[?]`, clé SSH `ed25519`/`ecdsa` seule, expiration jeton proxy `~3 600 s` (alerte `>= 50 min` dans `cockpit`).

---

## 2. Dimensionnement exact `C(0)` Full-VRAM, aiguillage 6 sous-paliers et extensibilité `250B` / `500B`

### 2.1 Pics VRAM exacts en mode `C(0)` Full-VRAM (`[VÉRIFIÉ]`)

Sur GPU haute capacité VRAM (`L4` pour `<= 50B`, `A100 40G/80G` et `H100 80G` pour `100B`), le palier **`C(0)` Full-VRAM** maintient l'intégralité de l'étape Takahashi en VRAM (`0` transfert PCIe H2D/D2H entre `p_1`, `p_2`, `p_3`, Garner 192 bits + retenue 2 passes + fusion Takahashi exécutés 100 % sur GPU), avec un surcoût fixe vérifié de `overhead = 0,60 Gio` (contexte CUDA + twiddles `80,04 Kio` + scratch retenue) :

- **`C(0-direct)`** : $S_a\,(S_{\text{out}}) + c\,(S_{\text{in}}) + R_1\,(S_{\text{out}}) + R_2\,(S_{\text{out}}) + d_{\text{buf}}\,(N_{\text{dir}}) + 0{,}60\text{ Gio}$
- **`C(0-kara)`** *(1 niveau Karatsuba $c = c_0 + B\,c_1$ in-VRAM, accumulation directe de $P_0, P_1$ dans $S_c$, zéro tampon additionnel pour $P_0/P_1$)* : $S_a\,(S_{\text{out}}) + c\,(S_{\text{in}}) + S_c\,(S_{\text{out}}) + R_{1,h}\,(S_{\text{in}}) + R_{2,h}\,(S_{\text{in}}) + d_{\text{buf}}\,(N_{\text{kara}}) + 0{,}60\text{ Gio}$

| Palier (pas final) | $S_{\text{in}}$ / $S_{\text{out}}$ (`Gio`) | $N_{\text{dir}}$ (`d_buf`) | **`C(0-direct)`** `[VÉRIFIÉ]` | $N_{\text{kara}}$ (`d_buf`) | **`C(0-kara)`** `[VÉRIFIÉ]` | GPUs compatibles `C(0)` (`V_budget = min(0,92·free, free - 1 Gio)`) |
|---|---:|---:|---:|---:|---:|---|
| **`50B`** (`25B→50B`) | `2,021` / `4,041` | `5·2^27` (`5,00 Gio`) | **`19,74 Gio`** | `5·2^26` (`2,50 Gio`) | **`17,24 Gio`** | **`L4`** (`20,7 Gio`), **`A100 40/80G`**, **`H100 80G`** |
| **`100B`** (`50B→100B`) | `4,041` / `8,082` | `5·2^28` (`10,00 Gio`) | **`38,89 Gio`** | `5·2^27` (`5,00 Gio`) | **`33,89 Gio`** | `C(0-direct)` : **`A100 80G`**, **`H100 80G`** (`72,8 Gio`) ; `C(0-kara)` : **`A100 40G`** (`36,4 Gio`, `+2,5 Gio` marge) |
| **`250B`** (`125B→250B`)\* | `10,103` / `20,205` | **`3·2^30`** (`24,00 Gio`) | `95,32 Gio` *(> 80G)* | `3·2^29` (`12,00 Gio`) | `83,32 Gio` *(> 80G)* | Hors `C(0)` ; **`A100/H100 80G`** tournent en **`C(i)-2buf` (`58,70 Gio` in-VRAM, `0` Bailey !)** + `71,2 Gio` RAM hôte |
| **`500B`** (`250B→500B`)\* | `20,205` / `40,410` | **`3·2^31`** (`48,00 Gio`) | `190,04 Gio` *(> 80G)* | `3·2^30` (`24,00 Gio`) | `166,04 Gio` *(> 80G)* | Hors `C(0)` ; **`A100/H100 80G`** tournent en **`C(i)` (`48,60 Gio` in-VRAM, marge CRT `31,42` bits)** + `142 Gio` RAM (tient dans les **`167 Gio`** mesurés d'`A100 80G` et projetés d'`H100 80G`) |

*\*Découverte arithmétique `250B` / `500B` `[VÉRIFIÉ]` : $L(125\text{B}) = 1\,355\,941\,238$, donc $2L = 2\,711\,882\,476 > 5\cdot 2^{29} = 2\,684\,354\,560$ (`+1,025 %`) — le mode direct exige **`N = 3·2^30` (`24,00 Gio`)** à `250B` et **`N = 3·2^31` (`48,00 Gio`)** à `500B` (marge CRT $192 - 128 - \log_2(3\cdot 2^{31}) = \mathbf{31{,}42\text{ bits}}$).*

### 2.2 Aiguillage VRAM unifié à 6 sous-paliers (`GM-COLAB-09` étendant `GM-EXACT-05`)

Sur la base du budget VRAM disponible `V_budget = min(0,92 · free, free - 1 Gio)` à `100B` (et abaissé dynamiquement à `20,5` / `18,0 Gio` pour `C(0-direct)` / `C(0-kara)` dès `N <= 50B`), le moteur CUDA sélectionne automatiquement le sous-palier optimal :

| Sous-palier | Fenêtre `V_budget` (`100B`) | Pic VRAM (`100B`) | Description technique | GPU cibles types |
|---|---:|---:|---|---|
| **`C(0-direct)`** | **`>= 40,0 Gio`** *(>= `20,5` à `50B`)* | **`38,89 Gio`** | Full-VRAM direct `5·2^28`, **`0` PCIe inter-étapes**, Garner+retenue+Takahashi sur GPU | `A100 80G`, `H100 80G`, `G4 96G` (`L4` à `50B`) |
| **`C(0-kara)`** | **`[35,0, 40,0) Gio`** *(`[18,0, 20,5)` à `50B`)* | **`33,89 Gio`** | Full-VRAM Karatsuba `5·2^27`, **`0` PCIe inter-étapes** | `A100 40G` |
| **`C(i)+`** | **`[15,5, 35,0) Gio`** | **`14,64 Gio`** | Direct `5·2^28` `1-buf` (`10,00`) + `d_in` résident (`4,04`) + `0,60` | `L4` (`22,5 Gio`, `V_budget ≈ 20,7 Gio`) |
| **`C(ii-b)`** | **`[12,5, 15,5) Gio`** | **`12,00 Gio`** | Karatsuba `5·2^27` double-tamponné + `d_in`, pipeline 3 étages PCIe | **`RTX 5080` local** (`13,51 Gio`), **`T4 --high-mem`** (`~13,5 Gio`) |
| **`C(i)`** | **`[10,8, 12,5) Gio`** | **`10,40 Gio`** | Direct `5·2^28` `1-buf`, pipeline 3 étages | GPU `12–16 Gio` VRAM partiellement occupée |
| **`C(iii)` Bailey** | **`< 10,8 Gio`** ou dépassement | **`<= 2,20 Gio`** | 4-step hors-VRAM, extensible `250B+` sur GPU `16 Gio` | Repli universel (`250B` local, GPU `< 12 Gio`) |

### 2.3 Projections de temps de calcul exact `100B` & `250B` par GPU (`[PROJETÉ]`)

Ancrage mesuré `[MESURÉ]` (`FibGPU/README.md` L173, `cuda-ntt` à `10B`) : **`RTX 5080`** = `962,82 ms` (`1,00×`), **`A100-SXM4-80GB`** = `944,78 ms` (`0,98×`, ~`0,90×` à `10 Gio` grâce aux `2 039 Go/s` HBM2e), **`L4`** = `1 922,67 ms` (`2,00×`), **`T4`** = `3 218,65 ms` (`3,34×`) ; **`H100 SXM5 80G`** (`3 350 Go/s` HBM3, ratio conservateur `~0,50×` `[PROJETÉ]`). Temps de calcul pur hors `T_setup` Colab (`~25–45 s`) :

| GPU (`arch`) | VRAM (`V_budget`) | RAM hôte | Mode `100B` | `50B→100B` `[PROJETÉ]` | DAG `{1B..100B}` `[PROJETÉ]` | Contrainte RAM & capacité `250B` / `500B` |
|---|---|---|---|---:|---:|---|
| **RTX 5080 Laptop** (`sm_120`, local `0 CU`) | `15,92` (`13,51 Gio`) | `63,4` (`31,0` WSL2) | **`C(ii-b)`** | **`5,09 s`** (`7,50 s` spill) | **`8,53 s`** (`10,94 s` spill) | `250B` via `C(iii)` Bailey (`~30,9 s` pas, `<= 2,2 Gio` VRAM + `51 Gio` spill). |
| **Colab `T4`** (`sm_75`) | `15,00` (`~13,5 Gio`) | **`12 Gio` std** `[MESURÉ]` / `~51 Gio` `--high-mem` | **`C(ii-b)`** | `~16,0 s` | `~26,7 s` | **Piège RAM** : `T4` std (`12 Gio`) échoue `exit 4` à `100B` même sous `spill-odirect` (`20,72 Gio`) → **`--high-mem` obligatoire dès `N > 10B`**. |
| **Colab `L4`** (`sm_89`) | `22,50` (`~20,7 Gio`) | **`52 Gio`** `[MESURÉ]` | **`C(i)+`** (`14,64 Gio`) | `~8,87 s` (`9,63 s` `C(ii-b)`) | `~15,3 s` | **`50B` passe en `C(0-direct)` (`19,74 Gio`, `0` PCIe)** ; `100B` en `"ram"` (`28,8 < 52 Gio`, `0` spill). |
| **Colab `A100 40G`** (`sm_80`) | `39,59` (`~36,4 Gio`) | `~83,5 Gio` `[PROJETÉ]` | **`C(0-kara)`** | **`~4,12 s`** | **`~6,82 s`** | `+2,5 Gio` de marge en `C(0-kara)` (`0` PCIe). |
| **Colab `A100 80G`** (`sm_80`, `--high-mem`) | `80,00` (`~72,8 Gio`) | **`167 Gio`** `[MESURÉ]` | **`C(0-direct)`** | **`~2,86 s`** | **`~5,56 s`** | **`250B` in-VRAM `C(i)-2buf`** (`58,7 Gio`, `~8,26 s` pas) ; **`500B` in-VRAM `C(i)`** (`48,6 Gio` VRAM, `142 < 167 Gio` RAM). |
| **Colab `H100 80G`** (`sm_90`) | `80,00` (`~72,8 Gio`) | `~167 Gio` `[PROJETÉ]` | **`C(0-direct)`** | **`~1,59 s`** | **`~3,09 s`** | **`250B` `~4,76 s`** (`C(i)-2buf`) ; **`500B` `C(i)`** ; indisponibilité backend `HTTP 503` à anticiper `[MESURÉ]`. |

---

## 3. Déploiement CUDA Colab à 2 niveaux (`GM-COLAB-10`, compatible `SEC-EXEC-01`)

### 3.1 Correction empirique sur l'image logicielle Colab GPU `[MESURÉ]`

L'audit de campagne `FibGPU` (`876e576` § 6.1, [`FibGPU/README.md`](../../FibGPU/README.md#L171)) établit que les VM GPU Colab (`T4`, `L4`, `A100`) exécutent **Ubuntu `24.04.4 LTS` (`glibc 2.39`), `g++ 13.3.0`, `GLIBCXX_3.4.30..33`, pilote NVIDIA `580.82.07`, CUDA `13.0` (`nvcc V13.0.88`), `libcufft.so.12`, `libzstd1`/`libzstd-dev 1.5.5`** — image strictement compatible avec WSL2 Ubuntu `24.04.5` (`glibc 2.39`, `nvcc 13.0`).

- **Preuve live `[MESURÉ]`** : le fatbinary précompilé local `FibGPU/build/fib_cuda` (`--cudart static`, cubins `sm_75;sm_80;sm_89;sm_90;sm_120` + PTX `compute_90`) a certifié `1M..10B` sans retouche sur `T4`, `L4` et `A100`. Sur `T4` (`F(1M)`), le déploiement précompilé (`wall = 21,41 s`) économise **`~50,2 s`** face à `--remote-build` (`wall = 71,57 s`), soit **`~0,18 CU` économisés par démarrage à froid sur `A100`** (`13,10 CU/h`).
- **Risque de dérive d'image (`CUDA 12.x` / `glibc 2.35`)** : si Google Colab bascule une file vers un pilote `< 580` (`CUDA 12.x`) ou Ubuntu `22.04` (`glibc 2.35`), un fatbinary lié sous `nvcc 13.0` / `glibc 2.39` échouerait en `cudaErrorInsufficientDriver` ou `GLIBC_2.38 not found`.

### 3.2 Stratégie normative à 2 niveaux et garde `SEC-EXEC-01` (`NoShellInjection`)

1. **Niveau 1 (défaut automatique) — Fatbinary précompilé local + sonde pré-vol 1 ligne** :
   - Une sonde pré-vol SSH vérifie `nvidia-smi` (version pilote/CUDA), `ldd --version` (`glibc`) et `sha256sum /tmp/fibcpugpu/fibcpugpu-cuda`.
   - Si `build/fibcpugpu-cuda` existe en local, `--remote-build` n'est pas forcé, et la VM satisfait `glibc >= 2.39 && driver >= 580` : `EnsureBinaryDeployed` téléverse atomiquement le fatbinary (`~400 Ko` car **`FibCPUGPU` n'a zéro dépendance `libcufft` ni `libflint`**, soit **`< 1 s` WAN** à `2,42 Mo/s` ; `0` upload si le SHA-256 distant coïncide).
2. **Niveau 2 (opt-in `--remote-build` ou repli automatique transparent)** :
   - Déclenché automatiquement si `build/fibcpugpu-cuda` est absent en local (poste sans `nvcc` 13.0) ou si la sonde pré-vol détecte `glibc < 2.39` / `driver < 580`, ou explicitement via `--remote-build`.
   - `DeployRemoteCUDABuild` produit une archive `tar` déterministe via `os.OpenRoot` contenant uniquement `engines/common/` + `engines/cuda/` (`~150 Ko`), vérifie le marqueur de cache distant `/tmp/fibcpugpu/.build-<tar_sha256[:16]>` (`0` recompilation sur session `--keep` chaude), puis compile `nvcc -arch=native -std=c++20 -O3 --cudart static` (`~8–15 s` pour 1 architecture native sans `libcufft`, portable `CUDA 12.x` **et** `CUDA 13.x` car aucun appel API exclusif CUDA 13 n'est requis).
3. **Conformité stricte `SEC-EXEC-01` (`NoShellInjection`) `[VÉRIFIÉ]`** :
   - Contrairement à [`FibGPU/internal/colab/runner.go:110`](../../FibGPU/internal/colab/runner.go) (`wsl -e bash -lc`) et [`deploy.go:145-156`](../../FibGPU/internal/colab/deploy.go), **`FibCPUGPU/internal/colab` interdit toute invocation `bash -lc`, `bash -c`, `sh -c`, `cmd /c` ou `powershell -Command` dans le code Go de production**.
   - Côté Windows/Linux local, `runner.go` invoque directement `wsl.exe -e /usr/bin/env COLAB_CLI_REQUEST_TIMEOUT=<sec> <colab_bin> --auth=adc [--config <wsl_path>] ...` (`cmd.Stdin = nil` / `os.DevNull`, conversion `--colab-config` via `wsl.exe -e wslpath -u`).
   - Côté VM distante (via `colab ssh -s <name> -- ...`), seuls des chemins normalisés par liste blanche `[A-Za-z0-9._/-]+` et des arguments constants (jamais d'entrée utilisateur brute) sont transmis, en préférant des sous-commandes unitaires séquentielles (`tar`, `make`, `sha256sum`) sans interpolation shell libre.

---

## 4. Orchestration 4 piliers (`--target hybrid`) sur `P1`, `P2a` et `P2b` & mur WAN

### 4.1 Régime `P1` — Calcul exact `calc` et `Milestone DAG` (`list`) `[VÉRIFIÉ]` / `[PROJETÉ]`

| Scénario `P1` (`100B`–`500B`) | Verdict 4 piliers | Justification chiffrée honnête |
|---|---|---|
| **1 seul jalon `F(100B)` ou DAG `{1B,10B,50B,100B}` sur hôte `RTX 5080`** | **Local seul (`0 CU`)** | Local `8,53 s` (`10,94 s` spill) `< T_setup` GPU (`~25–45 s`). Découper le pas `50B→100B` sur WAN exigerait d'uploader `F(50B)` (`4,34 Go` = **`29,9 min`** à `2,42 Mo/s`) : physiquement exclu. |
| **Double certification multi-architecture (`calc 100B --target hybrid`, `< 2 Ko`)** | **Pertinence sécurité maximale (`100 %`)** | Exécution parallèle **`RTX 5080 sm_120`** (`8,38 s`) × **`Colab GPU sm_80/89/75`** (ou **Colab CPU `EPYC`** `~4 min`, `0,018 CU`), comparaison des preuves IPC v3 (`1 063 o`) ; `exit 3` sur toute divergence SHA-256. |
| **Lots de $M$ jalons `100B` indépendants (`list --format none\|sci`, `< 2 Ko`/jalon)** | **Gain temps-mur dès `M >= 6`** | `RTX 5080` (`8,38 s`/jalon) + `A100 80G` (`5,56 s`/jalon + `35 s` setup, optimum entier) : **`M = 6`** (`5` loc / `1` A100) → `41,9 s` vs `50,3 s` (**`-16,7 %`**) ; **`M = 10`** (`6`/`4`) → **`57,2 s`** vs `83,8 s` (**`-31,7 %`**) ; **`M = 20`** (`10`/`10`) → **`90,6 s`** vs `167,6 s` (**`-45,9 %`**) `[PROJETÉ]`. Sur hôte sans GPU local, `K = 3` Colab CPU doublent (`+102 %`) le débit CPU dès `T_local > 40 s`. |
| **Extension `250B` / `500B` (`calc --format none\|sci`, `< 2 Ko`)** | **Avantage décisif `A100/H100 80G`** | Local `RTX 5080` (`C(iii)` Bailey `~30,9 s` pas `125B→250B` + `51 Gio` spill ; `500B` hors RAM `63,4 Gio`) vs `A100/H100 80G` **100 % in-VRAM sans Bailey** (`~8,26 s` / `~4,76 s` pas `250B`, `500B` faisable dans `167 Gio` RAM). |
| **Poste sans GPU `16 Gio` ou `< 23 Gio` RAM** | **Déblocage complet** | `L4` (`15,3 s` DAG `100B`), `T4 --high-mem` (`26,7 s`), `A100 80G` (`5,56 s`), ou `Colab CPU --high-mem` (`~4 min`, `0,018 CU`). |

### 4.2 Régime `P2a` — Découverte physique `range [100B..100B+W]` et `stride 100B` `[VÉRIFIÉ]` / `[PROJETÉ]`

- **`range [100B..100B+W]` (`--format none|sci|digest`) — gain majeur 4 piliers** :
  - **Limitation physique locale `[VÉRIFIÉ]`** : une paire roulante $(F_{k-1}, F_k)$ à `100B` pèse **`2 × 8,082 = 16,164 Gio`**, dépassant la VRAM totale de la `RTX 5080` (`15,92 Gio`) et de la `T4` (`15,0 Gio`). En local, seul le Pilier 1 (CPU 24T, `2` tuiles dans `34,7 Go` RAM) opère à `~6,0 t/s` `[PROJETÉ D03]`.
  - **Déblocage HBM/GDDR6 Colab GPU `[PROJETÉ]`** : `L4` (`22,5 Gio`) loge `1` tuile (`~9,6 t/s` brut GDDR6) ; `A100 80G` et `H100 80G` logent jusqu'à **`4` tuiles roulantes (`64,65 Gio` VRAM)** en HBM (*carry-lookahead* parallèle), atteignant `~40 t/s` (`A100`, conservateur) à `~65 t/s` (`H100 SXM`, et jusqu'à `> 400 t/s` tuilé smem `[PROJETÉ]`), avec amorçage Full-VRAM `~4–5 s` (`T_ready ≈ 40 s`, contre `254,3 s` pour `Colab CPU`).
  - **Gains mur mesurables (plancher `W_0 = 240` termes = `40 s` local)** :
    - À **`W = 500`** (`83,3 s` local seul) : **`45,7 s` (`1,83×`)** en froid `Local CPU + A100 40 t/s` (`44,6 s` / **`1,87×`** avec contribution `3×Colab CPU` pré-amorcée ou `A100 50 t/s`) · **`43,7 s` (`1,91×`)** avec `H100` (`65 t/s`).
    - À **`W = 1 000`** (`166,7 s` local seul) : **`56,5 s` (`2,95×`)** en froid `Local CPU + A100` (`53,5 s` / **`3,11×`** combiné `56,2 t/s`) · **`50,7 s` (`3,29×`)** avec `H100` *(contre un seuil `W > 2 425` pour `3×Colab CPU` sans GPU Colab)*.
- **`stride` Régime 3 autour de `100B` (`M` jalons indépendants, `--format none|sci|digest`)** :
  - Combinaison `RTX 5080` (`8,38 s`/jalon **`[PROJETÉ]`**, ancré PoC-3) + `A100 80G` (`~4,5 s`/jalon Full-VRAM `[PROJETÉ]`) ou `H100 80G` (`~3,0 s`/jalon) + `3×Colab CPU` (`+0,012 jalon/s`, `T_prov = 35 s` — la contribution `3×Colab CPU` suppose un pré-amorçage ; en démarrage à froid `T_seed ≈ 254 s`, `RTX 5080 + A100` seul donne `52,0 s` / `169,2 s` / `315,6 s`) :
    - **`M = 10`** : `83,8 s` local → **`51,5 s` (`1,63×` `A100` pré-amorcé ; `52,0 s` froid)** / **`47,5 s` (`1,76×` `H100`)** ;
    - **`M = 50`** : `419 s` local → **`164,5 s` (`2,55×` `A100` pré-amorcé ; `169,2 s` froid)** / **`133,5 s` (`3,14×` `H100`)** ;
    - **`M = 100`** : `838 s` local → **`305,7 s` (`2,74×` `A100` pré-amorcé ; `315,6 s` froid)** / **`241,0 s` (`3,48×` `H100`)**.

### 4.3 Régime `P2b` — `stream 0..100B` sur les 7 profils, *pull-queue* et preuve 3-hash N-voies

Calibration GPU `[PROJETÉ]` ancrée sur `RTX 5080 Laptop` (`60 SM × ~2,85 GHz = 171,0 SM·GHz`, GDDR7 `828,3 Go/s` `[MESURÉ]`) : `BlockAdd` compute-bound sur `SM·GHz` (`64` pipes INT32/SM), `Leapfrog Q^32` borné par bande passante VRAM (`8 o/terme`) :

| Pilier / Matériel | Arch / VRAM | Ratio INT32 | `mod 2^64` brut (`0..100B`) | `mod` 3-hash (`0..100B`) | `sci P=7` (`0..100B`) | `sci P=34` (`0..100B`) | `Leapfrog Q^32` VRAM | Statut |
|---|---|---:|---:|---:|---:|---:|---:|---|
| **Local GPU — RTX 5080** | `sm_120` / `15,92 Gio` | `1,00×` | **`36,43 ms`** (`2 745 G/s`) | **`411,83 ms`** (`242,8 G/s`) | **`1,80 s`** (`55,7 G/s`) | **`3,10 s`** (`32,2 G/s`) | **`103,5 G/s`** (`828 Go/s`) | `[MESURÉ]` |
| **Local CPU — Ultra 9 (`24T`)** | AVX2 / `63,4 Gio` | — | `310,34 ms` (`322,2 G/s`) | `~12,6 s` (`7,94 G/s`) | `~30,2 s` (`3,31 G/s`) | `~41,8 s` (`2,39 G/s`) | — | `[MESURÉ]` / `[PROJETÉ]` |
| **Colab CPU — `1×` / `3×` EPYC `8T`** | AVX2 / `51 Gio`/VM | — | `1,29 s` / `0,43 s` | `~66 s` / `~22 s` | `~172 s` / `~57 s` | `~242 s` / `~81 s` | — | `[MESURÉ PoC]` / `[PROJETÉ]` |
| **Colab GPU — `T4`** | `sm_75` / `15,0 Gio` | `0,33×` | `111,2 ms` (`899 G/s`) | **`1,26 s`** (`79,5 G/s`) | **`5,48 s`** (`18,2 G/s`) | **`9,48 s`** (`10,6 G/s`) | `32,5 G/s` (`260 Go/s`) | `[PROJETÉ]` |
| **Colab GPU — `L4`** | `sm_89` / `22,5 Gio` | `0,61×` | `59,7 ms` (`1 675 G/s`) | **`674,5 ms`** (`148,2 G/s`) | **`2,94 s`** (`34,0 G/s`) | **`5,08 s`** (`19,7 G/s`) | `31,9 G/s` (`255 Go/s`) | `[PROJETÉ]` |
| **Colab GPU — `A100 40G / 80G`** | `sm_80` / `40–80 Gio` | `0,89×` | `40,9 ms` (`2 444 G/s`) | **`462,5 ms`** (`216,2 G/s`) | **`2,02 s`** (`49,6 G/s`) | **`3,49 s`** (`28,7 G/s`) | `165 / 216 G/s` (`1,32 / 1,73 To/s`) | `[PROJETÉ]` |
| **Colab GPU — `H100 PCIe / SXM5`** | `sm_90` / `80 Gio` | `1,17×` / `1,53×` | `31,0 / 23,8 ms` | **`351 / 269 ms`** | **`1,53 / 1,18 s`** | **`2,65 / 2,03 s`** | `213 / 356 G/s` (`1,70 / 2,85 To/s`) | `[PROJETÉ]` |

- **File dynamique *pull-queue / work-stealing* (zéro blocage / zéro *tail-stall*)** : à `t = 0`, Piliers 1+2 locaux tirent immédiatement des tranches `[a_i..b_i]` calibrées (`~1–2 s`/tranche, alignées sur multiples exacts de `L_anchor = 65 536` en `sci-stream`). Pilier 3 (`Colab CPU`, prêt à `~12,7 s`) et Pilier 4 (`Colab GPU`, prêt à `~25–45 s`) rejoignent la même file dès leur démarrage achevé : si le local finit avant Colab, zéro attente bloquante et zéro *tail-stall* malgré l'écart `50×–100×` entre piliers.
- **Preuve algébrique d'invariance bit-à-bit N-voies du 3-hash (`[VÉRIFIÉ]`)** : pour toute partition disjointe $[A, B] = \bigsqcup_{w=1}^{W} S_w$ sur $W$ workers hétérogènes (`x86_64` AVX2, `sm_120`, Colab EPYC/Xeon, Colab `sm_75/80/89/90`) :
  1. Chaque indice absolu $k \in [A, B]$ produit une projection canonique `val_k` (`GM-STREAM-07`, [Dossier 06](06-poc-streaming-sci-et-formats.md#L217-L226)) indépendante de l'architecture : `val_k = F(k) mod M` (ou `((r_1 << 32) | r_2)` en `crt2x32`) pour `mod-stream`, `val_k = q_k ^ (e10_k * 0x9e3779b97f4a7c15ULL)` pour `sci-stream` (`P <= 18`), et `val_k = splitmix64(q_hi) ^ q_lo ^ (e10_k * 0x9e3779b97f4a7c15ULL)` pour `sci-stream` (`19 <= P <= 34`, arrondi exact *half-to-even* via `Q64.64`/`Q116.76` + bascule déterministe `BF512` ancrée aux multiples globaux de `L_anchor = 65 536`).
  2. Les trois accumulateurs `xor64 = ⊕ val_k`, `sum64 = (∑ val_k) mod 2^64` et `mix64 = ⊕ splitmix64(k ^ splitmix64(val_k))` utilisent l'indice global absolu `k` (jamais un ID de thread/bloc/worker).
  3. $(\mathbb{Z}/2^{64}\mathbb{Z}, \oplus)$ et $(\mathbb{Z}/2^{64}\mathbb{Z}, +)$ étant des **monoïdes abéliens** (associatifs et commutatifs), la fusion finale `XOR(xor64_w)`, `SUM(sum64_w) mod 2^64`, `XOR(mix64_w)` est **strictement identique bit-à-bit** indépendamment de `W`, de la granularité des tranches, de l'ordre d'arrivée et des architectures. Charge utile WAN : **`24 o`/worker** (`3 × uint64`) + `fallback_bf512_count` (`< 256 o` JSONL).
- **Seuils honnêtes de rentabilité temps-mur face à `T_prov = 35 s` (`[PROJETÉ]`)** :
  - **`stream 0..100B` avec `RTX 5080` locale → zéro gain temps-mur** (`0,41 s` `mod` 3-hash / `3,10 s` `sci P=34`, `8×`–`85×` plus rapide que le boot Colab GPU ; l'hybride y sert à la vérification croisée multi-architecture uniquement).
  - **`stream --format digest` massif (`N >> 100B`) sur poste avec `RTX 5080`** : gain net `>= 20 %` dès **`N >= 1,83T` (`H100 SXM`) / `2,13T` (`A100`)** en `sci P=34` (`plancher 1,21T`), et dès **`N >= 13,2T` (`H100`) / `15,3T` (`A100`)** en `mod` 3-hash (`plancher 8,78T`), ou dès `>= 15–20` passes `0..100B` sur session `--keep` chaude.
  - **Hôte sans GPU local (`CPU 24T` `2,39 G/s` + Colab `L4`/`A100`)** : `sci P=34` franchit le seuil dès **`N_0 = 84B` (`< 100B`)** et atteint `>= 20 %` de gain dès **`N = 110B`** (`46 s → 36 s`).

### 4.4 Mur WAN amplifié sur GPU et matrice des rejets statiques `exit 2`

À `4,155 Mo/s` download (`2,416 Mo/s` upload) mesurés en `PoC-7` ([Dossier 07](07-poc-colab-cpu-et-coexecution.md#L96-L115)) :

| Charge transférée sur WAN SSH | Taille `"FIBC"` v1 | Durée WAN (`4,155 Mo/s`) `[VÉRIFIÉ / PROJETÉ]` | Surcoût CU Colab CPU High-RAM (`0,26 CU/h`) | Surcoût CU Colab `L4` (`~3,09 CU/h`) | Surcoût CU Colab `A100` (`13,10 CU/h`) | Politique normative `FibCPUGPU` |
|---|---:|---:|---:|---:|---:|---|
| **Preuve IPC v3** (`COMMIT+CHALLENGE+PROOF`) | **`1 063 o`** | **`< 0,3 ms`** | **`~0,0000 CU`** | **`~0,0000 CU`** | **`~0,0000 CU`** | **Chemin par défaut** (`calc`, `list`) |
| **Digest 3-hash** (`stream`/`range`/`stride`) | **`24 o`/worker** | **`< 0,1 ms`** | **`~0,0000 CU`** | **`~0,0000 CU`** | **`~0,0000 CU`** | **Chemin par défaut** (`stream`, sharding) |
| **`F(1B)`** `.fibc` | `86,78 Mo` | `20,9 s` | `+0,0015 CU` | `+0,018 CU` | `+0,076 CU` | Autorisé (`<= 256 Mio`) |
| **`F(100B)`** `.fibc` | `8,678 Go` | **`34,81 min`** | `+0,151 CU` | **`+1,79 CU`** | **`+7,60 CU`** | **Rejet `exit 2` sans `--allow-wan-export`** |
| **Liste `{1B..100B}`** (`4` trames `.fibc`) | `13,972 Go` | **`56,04 min`** | `+0,243 CU` | `+2,89 CU` | **`+12,24 CU`** | **Rejet `exit 2` sans `--allow-wan-export`** |
| **`range`/`stride --format bin`** (`1B`+) | `86,8 Mo`–`8,68 Go`/terme | `20,9 s`–`34,8 min`/terme | Non borné | Non borné | Non borné | **Rejet statique absolu `exit 2`** |
| **`stream --format sci\|sci-bin\|mod`** | `800 Go`–`5 To` (`100B`) | **`53 h`–`330 h`** | Non borné | Non borné | Non borné | **Rejet statique absolu `exit 2`** |

---

## 5. Décisions normatives `GM-COLAB-01..08` actualisées et `GM-COLAB-09..12` (`PRD.md` v1.2)

### 5.1 Registre complet des 12 décisions Google Colab (`52` décisions `/grill-me` closes en v1.2)

| ID | Sujet | Décision normative définitive (`PRD.md` v1.2) | Source |
|---|---|---|---|
| **`GM-COLAB-01`** | Défaut `0 CU` & isolation AST | **`--target local` (`0 CU`) reste l'unique défaut immuable.** `J0`–`J4` = `10/11`, `ZeroColabAndZeroCU`. En `J5`, feuille unique `internal/colab` (`11/12`), **`TestZeroCULocalPaths`** étendu pour bannir `--target colab` **et** `--target hybrid` dans `internal/{dag,fibc,oracle,protocol,sysinfo,bench}` ; `ErrColabForbidden` intact dans `tests/`. | `07` § 6.1, § 5.4 |
| **`GM-COLAB-02`** | Portabilité binaire CPU + GPU | **CPU Colab** : `-march=haswell -mavx2 -mbmi2 -madx` (`0/6` AVX-512, `SHA-NI` CPUID dynamique, `--high-mem` requis `> 10B`). **GPU Colab** : image mesurée **Ubuntu `24.04.4`, `glibc 2.39`, CUDA `13.0` (`nvcc 13.0.88`), pilote `580.82.07`** ; fatbinary `fibcpugpu-cuda` (`--cudart static`, `sm_75..sm_120` + `compute_90`) portable en direct ; **`T4` exige `--high-mem` dès `N > 10B`** (`12 Gio` RAM std). | `07` § 2, `876e576` § 6.1 |
| **`GM-COLAB-03`** | `P1` exact `1B..100B+` sur Colab | **Colab CPU High-RAM** (`0,26 CU/h`) = repli économique + oracle `< 2 Ko` (`~0,018 CU` à `100B`). **Colab GPU** (`t4\|l4\|a100\|h100\|g4`) = palier `C(0)` Full-VRAM / `250B`–`500B` in-VRAM + oracle multi-architecture (`sm_80/89/75` × `sm_120`) à preuve **`< 2 Ko`** sans download `8,68 Go`. | `07` § 5.1, § 2, § 4.1 |
| **`GM-COLAB-04`** | `P1` `Milestone DAG` (`C4`) | Zéro transfert d'état intermédiaire WAN (`1,74 Go` = `12 min`). Zéro délestage DAG vers Colab CPU avec `RTX 5080`. Sous `--target hybrid` avec Colab GPU (`l4`/`a100`), rentable dès **`M >= 6` jalons indépendants `100B`** (`-16,7 %` à `-45,9 %`) ou pour double certification croisée `< 2 Ko`. | `07` § 5.2, § 4.1 |
| **`GM-COLAB-05`** | `P2a` `range`/`stride` & WAN | **Rejet statique `exit 2`** de `--format bin` (`"FIBC"` v1) sous `--target colab\|hybrid`. Sharding pondéré `Local + K_cpu (0..3) + K_gpu (0..1)` autorisé en `--format none\|sci\|digest` (`sci` plafonné `<= 100 000` termes / `<= 5 Mo` WAN par défaut), débloquant `range [100B..100B+W]` sur `L4`/`A100`/`H100` (`2,95×–3,29×` à `W=1 000`) et `stride 100B` (`2,74×–3,48×` à `M=100`). | `07` § 5.3, § 4.2 |
| **`GM-COLAB-06`** | `P2b` `stream 0..100B` en $O(1)$ | **Rejet statique `exit 2`** des exports fichiers (`sci`, `sci-bin`, `mod`) sous `--target colab\|hybrid`. `--format digest` (`24 o`/worker, `{xor64, sum64, indexed_mix_xor64}`) autorisé sur `--target colab\|hybrid` en file *pull-queue* ; sur `0..100B` avec `RTX 5080`, le local reste plus rapide (`0,41–3,10 s < T_prov`) ; gain temps-mur `>= 20 %` dès `1,83T–2,13T` (`sci P=34`) ou `110B` sans GPU local. | `07` § 5.1, § 4.3 |
| **`GM-COLAB-07`** | Contrat CLI `J5`, `ClusterGuard` & `SEC-EXEC-01` | Grammaire fermée `--target <local\|colab\|hybrid>`, `--accelerator <cpu\|t4\|l4\|a100\|h100\|g4\|auto>`, `--workers <1..3>` (CPU seul), `--colab-gpu <none\|t4\|l4\|a100\|h100\|g4>`, `--colab-cpu-workers <0..3>`, `--high-mem`, `--remote-build`, `--max-cu`, `--keep` (`1` VM Colab totale max), `--colab-config`, `--allow-wan-export`. Invariant **`NoColabTPU`** (TPUs `v5e1`/`v6e1` → `exit 2`). `SessionGuard`/`ClusterGuard` armés avant `colab new`, `Close()` parallèle sous `context.WithoutCancel(30s)`, `StopAll` 2 passes `[?]`, invocation directe `wsl.exe -e /usr/bin/env` (`0` shell `SEC-EXEC-01`), bloc JSON `"colab"` `omitempty`. | § 1.3, § 3.2, § 5.2 |
| **`GM-COLAB-08`** | Séquencement jalon `J5` (`T16`–`T19`) | `J0`–`J4` restent 100 % locaux (`0 CU`, `10/11`). `J5` est découpé en **`4` tickets atomiques `T16`–`T19`** (`FM-27`–`FM-32`) dans le même DAG **`11/12`** (aucun 12e paquet), `100 %` CI Go `0 CU`, smoke gates opt-in CPU `< 0,01 CU` et GPU `< 0,15 CU`, verrou *One-Way Door* `SEC-CU-01` dans `cockpit/`. | § 5.4 |
| **`GM-COLAB-09`** | **Nouveau** — Profils GPU Colab, `--high-mem` & aiguillage 6 sous-paliers | Aiguillage unifié sur `V_budget` : **`C(0-direct)`** (`>= 40,0 Gio` ; `>= 20,5` à `50B`) → **`C(0-kara)`** (`[35,0, 40,0)`) → **`C(i)+`** (`[15,5, 35,0)`) → **`C(ii-b)`** (`[12,5, 15,5)`) → **`C(i)`** (`[10,8, 12,5)`) → **`C(iii)` Bailey** (`< 10,8`). Normalisation `lower → UPPER` avant `colab new --gpu` (anti-fallback `A100`). `auto` conservateur : `cpu` (`< 100M` ou `--engine cpu`), `l4` (`100M..100B`), `a100` (`> 100B`), jamais `g4`/`h100`. `--high-mem` activé pour `a100`, requis si `N > 10B` sur `cpu`/`t4`, ignoré + warning `stderr` sur `l4`/`g4`/`h100`. | § 1.3, § 2 |
| **`GM-COLAB-10`** | **Nouveau** — Déploiement CUDA Colab à 2 niveaux (`SEC-EXEC-01`) | **Fatbinary précompilé local par défaut** (`EnsureBinaryDeployed` SHA-256 après sonde 1 ligne `glibc >= 2.39 && driver >= 580`, économise `~50,2 s` / `~0,18 CU` sur `A100`). **`--remote-build`** en opt-in explicite **et** repli automatique (binaire local absent ou dérive `CUDA 12.x`/`glibc 2.35`) via archive `tar` `os.OpenRoot` (`engines/common` + `engines/cuda`), cache `/tmp/fibcpugpu/.build-<sha[:16]>`, `nvcc -arch=native`, zéro shell hôte (`NoShellInjection`). | § 3 |
| **`GM-COLAB-11`** | **Nouveau** — Orchestration 4 piliers (`--target hybrid`) & garde WAN | Plafond strict `<= 1` VM GPU Colab (`HTTP 503` au-delà) + `0..3` VMs CPU Colab (concurrence mixte validée en `T19` avec repli propre sur `HTTP 503`). `calc` = double certification croisée `< 2 Ko` (`exit 3` sur divergence SHA-256) ; `list` = branches indépendantes ou double certification ; `range`/`stride`/`stream` = *pull-queue* + réduction 3-hash N-voies (`24 o`/worker). **Rejet statique `exit 2`** de tout `.fibc` WAN `> 256 Mio` sans `--allow-wan-export` (évite `+7,60 CU` sur `A100`). | § 1.3, § 4 |
| **`GM-COLAB-12`** | **Nouveau** — Budgets `--max-cu` recalibrés, coupe-circuit mur & `NoColabTPU` | Table `--max-cu` recalibrée sur tarifs réels (`0,08 / 0,26 / ~1,5 / ~3,09 / 13,10 / ~18+ CU/h`), double garde (pré-vol `cu_balance >= max_cu` + **coupe-circuit chronomètre mur interne** palliant la latence de consolidation `colab usage`), invariant **`NoColabTPU`**, `100 %` CI Go `0 CU` derrière `CommandRunner` simulé, `ErrColabForbidden` dans `tests/`, verrou `cockpit/` `SEC-CU-01`. | § 1.3, § 5.3 |

### 5.2 Grammaire CLI fermée, rejets statiques `exit 2` et bloc JSON `"colab"` (`J5`)

```text
Options opt-in Colab / 4 piliers (rejetées en exit 2 si --target local) :
  --target <local|colab|hybrid>             Cible d'exécution (défaut : local, 0 CU strict)
  --accelerator <cpu|t4|l4|a100|h100|g4|auto>  Accélérateur pour --target colab (défaut : auto)
  --workers <1..3>                          Nombre de VMs CPU sous --target colab --accelerator cpu (défaut : 1)
  --colab-gpu <none|t4|l4|a100|h100|g4>     Pilier 4 sous --target hybrid (défaut : none ; max 1 VM GPU)
  --colab-cpu-workers <0..3>                Pilier 3 sous --target hybrid (défaut : 0 si --colab-gpu != none, sinon 1)
  --high-mem                                Forme High-RAM (activée sur a100 ; requise N > 10B sur cpu/t4 ; ignorée+warning sur l4/g4/h100)
  --remote-build                            Force la compilation distante nvcc -arch=native (sinon fatbinary par défaut + repli auto)
  --max-cu <float>                          Plafond budget CU dur par invocation (défaut et hard cap selon profil § 5.3)
  --keep                                    Conserve la session (1 seule VM Colab totale uniquement ; > 1 VM -> exit 2)
  --colab-config PATH                       Fichier d'état isolé --config (converti par wsl.exe -e wslpath -u sous Windows)
  --allow-wan-export                        Opt-in explicite pour rapatrier en WAN un .fibc > 256 Mio sur calc/list
```

**Rejets statiques `exit 2` avant tout appel réseau (`0 CU`)** :
1. Tout TPU (`tpu*`, `v2`, `v3`, `v5e*`, `v6e*`) sur `--accelerator` ou `--colab-gpu` → **`exit 2`** (`NoColabTPU`).
2. Tout drapeau Colab avec `--target local` (ou sans `--target`) → **`exit 2`**.
3. `--target hybrid` avec `--colab-cpu-workers 0` et `--colab-gpu none`, ou combiné avec `--accelerator` / `--workers` → **`exit 2`**.
4. `--target colab` combiné avec `--colab-gpu` ou `--colab-cpu-workers`, ou `--accelerator != cpu` combiné avec `--workers > 1` → **`exit 2`**.
5. `--remote-build` sur `--target local` ou sans pilier GPU Colab actif → **`exit 2`**.
6. `--target colab|hybrid` sur : `range`/`stride --format bin`, `stream --format sci|sci-bin|mod`, `verify`, `doctor`, `bench --calibrate`/`--profile`, `bench --target hybrid`, `calc --workers > 1` → **`exit 2`**.
7. `--target colab|hybrid` sur `calc`/`list --format bin` si volume estimé `> 256 Mio` sans `--allow-wan-export` → **`exit 2`**.
8. `--keep` si le total de VMs Colab demandées dépasse `1` ; `--max-cu <= 0` ou `--max-cu > HardMaxCU(profile)` → **`exit 2`**.

**Extension rétrocompatible `--json` (`schema_version = 1`, `snake_case` conforme `GM-SYS-05`)** : sous `--target local`, le champ `"colab"` est strictement omis (`omitempty`). Sous `--target hybrid` (et sous `--target colab`, où `"accelerator"` remplace `"colab_gpu"`/`"colab_cpu_workers"`, avec `"shards"` en `omitempty` sur `range`/`stride`/`stream`), il expose :

```json
{
  "colab": {
    "target": "hybrid",
    "pillars_active": ["local_cpu", "local_gpu", "colab_cpu", "colab_gpu"],
    "colab_gpu": "a100",
    "colab_cpu_workers": 2,
    "high_mem": true,
    "remote_build": false,
    "vram_tier_remote": "C(0-direct)",
    "cu_before": 3790.34,
    "cu_after": 3790.21,
    "cu_delta": 0.13,
    "sessions_leaked": 0
  }
}
```

### 5.3 Table normative des budgets `--max-cu` et double coupe-circuit (`GM-COLAB-12`)

| Profil | Tarif de référence (`CU/h`) | Défaut `--max-cu` | Plafond dur `HardMaxCU` (`> cap → exit 2`) | Autonomie couverte au défaut |
|---|---:|---:|---:|---:|
| `cpu` (`K = 1`) | `0,08` / `0,26` `[MESURÉ PoC]` | **`0,05 CU`** | **`0,50 CU`** | `~11,5 min` (`--high-mem`) |
| `cpu` (`K = 2..3`) | `0,52` / `0,78` `[MESURÉ PoC]` | **`0,15 CU`** | **`0,50 CU`** | `~11,5 min` (`K = 3`) |
| `t4` | `~1,50` `[PROJETÉ]` | **`0,25 CU`** | **`1,00 CU`** | `~10,0 min` |
| `l4` | **`~3,09`** eff. `[MESURÉ]` | **`0,30 CU`** | **`1,50 CU`** | `~5,8 min` (couvre cold `44 s` + `100B`) |
| `a100` / `g4` | **`13,10`** `[MESURÉ]` / `~8,9` `[PROJETÉ]` | **`0,75 CU`** | **`2,50 CU`** | `~3,4 min` sur `A100` (couvre cold + `100B` `C(0)` + marge proxy) |
| `h100` | `~18,05+` `[PROJETÉ]` | **`1,50 CU`** | **`4,00 CU`** | `~4–5 min` |
| `hybrid` (GPU + `K` CPU) | Somme des piliers actifs | **`def_gpu + def_cpu(K)`** | **`min(5,00, hard_gpu + hard_cpu)`** | Ex. `l4 + 3×cpu` : déf. `0,45`, dur `2,00` |
| Smoke gates `T19` | `cpu` / `t4`–`l4` précompilé | **`<= 0,01` (CPU) / `<= 0,15` (GPU)** | Strictement borné `< 90 s` | `sessions_leaked == 0` obligatoire |

*Double garde CU* : (1) pré-vol `cu_balance >= --max-cu` et `est_cu <= --max-cu` avant tout `colab new` (`exit 4`) ; (2) chronomètre mur interne `elapsed × max(cu_rate_per_hour, profile_rate) / 3600 >= --max-cu → ClusterGuard.Close()` sous `context.WithoutCancel(30s)` + `exit 5` (insensible au délai de consolidation du grand livre `colab usage`), le tout sous les garde-fous cumulés `25/30 CU` de `cockpit/`.

### 5.4 Architecture Go invariante (`11/12`) et découpage `J5` (`T16`–`T19`, `FM-27`–`FM-32`)

- **DAG Go strictement conservé (`0` 12e paquet)** : **`10` paquets / `11` arêtes** en `J0`–`J4` (`0 CU`) → **`11` paquets / `12` arêtes / `5` feuilles pures** en `J5` par ajout de l'unique feuille `internal/colab` importée exclusivement par `internal/cli` (`cmd_colab.go`, `colab_exec.go`, `hybrid_exec.go`).
- **11 invariants mécanisés (`internal/invariants_test.go`)** : en `J5`, `ZeroColabAndZeroCU` laisse place à **`TestZeroCULocalPaths`** (`--target colab|hybrid` interdits hors `cli`/`colab`) et **`NoColabTPU`** (bannissant les TPU `v5e1`/`v6e1`), en maintenant **`NoShellInjection`** (`SEC-EXEC-01`) et **`ErrColabForbidden`** dans `tests/`.
- **Découpage `J5` en `4` tickets atomiques (`T16`–`T19`) et `6` parcours (`FM-27`–`FM-32`)** :
  - **`T16` (`0 CU`, `FM-27`)** : feuille pure `internal/colab` (`runner.go` `wsl.exe -e /usr/bin/env` CPU+GPU, `guard.go` `SessionGuard`/`ClusterGuard` `WithoutCancel(30s)` + `StopAll` 2 passes `[?]`, `budget.go` multi-profils + chronomètre mur, `deploy.go` 2 niveaux fatbinary + `DeployRemoteCUDABuild` `os.OpenRoot`, `doctor.go`), `arch_test.go` `11/12`, `TestZeroCULocalPaths` + `NoColabTPU`, tests 100 % mockés `0 CU`.
  - **`T17` (`0 CU`, `FM-31` build)** : palier CUDA **`C(0)` Full-VRAM** (`C(0-direct)` + `C(0-kara)` + `C(i)+` intégrés à l'aiguillage 6 sous-paliers + extensions `3·2^30`/`3·2^31` `250B`/`500B`) et cible `Makefile remote-build` portable `CUDA 12.x/13.x` (`sm_75..sm_120`, `0` spill PTX).
  - **`T18` (`0 CU`, `FM-27`, `FM-28`)** : câblage CLI `--target colab|hybrid` (4 piliers), `cmd_colab.go`, `colab_exec.go`, `hybrid_exec.go` (file *pull-queue*, double certification `calc` `< 2 Ko`, réduction `oracle.MergeDigest3Hash`), matrice complète des rejets statiques `exit 2` testée à `0 CU`.
  - **`T19` (opt-in live + `cockpit/`, `FM-29`–`FM-32`)** : smoke gates `scripts/check-colab-cpu-smoke.sh` (`<= 0,01 CU`, `FM-29`), oracle distant `F(100B)` `< 2 Ko` (`FM-30`), `scripts/check-colab-gpu-smoke.sh` (`<= 0,15 CU`, fatbinary + `--remote-build` sur `t4`/`l4`, `FM-31`), validation hybride 4 piliers (`stream 0..100M --format digest` + double certif `calc` + concurrence mixte `1 GPU + K CPU`, `FM-32`), audit `docs/audits/j5-colab-4pillars.md`, exposition `cockpit/` derrière verrou *One-Way Door* `SEC-CU-01`, revue `IA-R3` et feu vert `IA-R4`.

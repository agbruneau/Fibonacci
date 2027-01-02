# Comparatif des régimes et moteurs — FibTitan (`GPU/`)

> **Portée** : aiguillage paresseux des régimes $\mathcal{R}_0$ à $\mathcal{R}_3$, frontières de bascule, complexités asymptotiques et synthèse `[MESURÉ]` vs `[PROJETÉ]`
> **Source de vérité** : [`internal/sysinfo/plan.go`](../../internal/sysinfo/plan.go), [`internal/sysinfo/probe.go`](../../internal/sysinfo/probe.go), [`internal/sysinfo/toom.go`](../../internal/sysinfo/toom.go)

## 1. Vue d'ensemble des quatre régimes

`FibTitan` aiguille chaque requête (`calc`, `list`, `plan`, `campaign`) de façon paresseuse sur **quatre régimes d'exécution** ($\mathcal{R}_0$ à $\mathcal{R}_3$) et **trois moteurs** (`inproc`, `fibtitan-cpu`, `fibtitan-cuda`), gouvernés par une source de vérité unique : `sysinfo.ShouldUseInproc` et `sysinfo.PlanExecution` ([`internal/sysinfo/plan.go`](../../internal/sysinfo/plan.go)).

| Régime | Condition d'activation (`--engine auto`) | Moteur & stratégie (`ExecutionPlan.Strategy`) | Pile arithmétique & E/S | Empreinte RAM / Disque |
|---|---|---|---|---|
| **$\mathcal{R}_0$** | $0 \le N \le 93$ (`fib`) ; $0 \le N \le 92$ (`lucas` / `pair`), `--leaf-limbs 0` | `inproc` · `uint64-registers` (`0` sous-processus) | Boucle directe en registres `uint64` | `4 KiB` RAM · `0 o` disque (`< 1 ms` en processus) |
| **$\mathcal{R}_1$** | $94 \le N \le 50\,000\,000$ (`fib`) ou $93 \le N \le 50\,000\,000$ (`lucas`/`pair`), ou `--engine inproc` | `inproc` · `inproc-big-int` (`0` sonde `nvidia-smi`) | Récurrence de Takahashi à 2 carrés purs sur `math/big` + `Milestone DAG` (`list`) [[1]](../REFERENCES.md#ref-1) | `max(64 KiB, 6 × ResultBytes)` (`ResultBytes` bi-trame en `pair`, `×2` dans `fastpath.ComputeSingle`) · `0 o` disque |
| **$\mathcal{R}_2$** | `parentLimbs <= LeafLimbs` (jusqu'à `F(37,1B)` sur feuille `1,50 GiB` ; jusqu'à `~F(247,5B)` sur `G4 96 GiB`) | `fibtitan-cuda` (si GPU + binaire présents) sinon `fibtitan-cpu` · `direct-15smooth` | Feuille unique NTT `3×64` bits `15-smooth` (têtes Winograd-3/5/15 + DIF/DIT L1 sur CPU ou colonnes/Bailey 4-step sur CUDA) + CRT Garner 192 bits [[4]](../REFERENCES.md#ref-4), [[5]](../REFERENCES.md#ref-5), [[7]](../REFERENCES.md#ref-7) | `100%_RAM` (`4 × parentBytes` CUDA / `10 × parentBytes` CPU, `+ S_fib` en `pair`) · `PeakDiskBytes = 0` |
| **$\mathcal{R}_3$** | `parentLimbs > LeafLimbs` jusqu'à $N = 2{,}5 \times 10^{18}$ (`MaxBitlen = 2^61`) | `fibtitan-cuda` (prioritaire) ou `fibtitan-cpu` · `ooc-toom-ram`, `ooc-toom-incremental`, `ooc-sb2-compact` ou `ooc-sb3-compact` | Décomposition Toom-2..6 (`100%_RAM` jusqu'à `~F(241B)` sur `50,98 GiB`, puis spill NVMe sur `SlabFile` `io_uring_direct` / `O_DIRECT` + `PUNCH_HOLE` et racines compactes `SB2x2`/`SB3x3`) [[8]](../REFERENCES.md#ref-8), [[9]](../REFERENCES.md#ref-9) | Borné par `RAMAvail - 6 GiB` et `DiskFree - 35 GiB` · zéro donnée temporaire résiduelle en fin d'exécution (`D-08`) |

> **Précision sur la frontière $\mathcal{R}_2 / \mathcal{R}_3$ (`parentLimbs = Limbs/2 + 2`)** : sur la station locale `RTX 5080 16 GiB` WDDM (`DefaultGPULeafLimbs = 3 << 26 = 201 326 592` limbes = `1,50 GiB`), le plafond exact d'une feuille unique $\mathcal{R}_2$ est $N = 37\,119\,342\,810$ (`F(37,1B)`). Au-delà, `PlanExecution` bascule en $\mathcal{R}_3$ tout en conservant le mode **`100%_RAM`** (`Strategy = "ooc-toom-ram"`, `PeakDiskBytes = 0`, zéro écriture disque) tant que `baseRAM + 2 × productBytes <= RAMAvail - 6 GiB` (soit jusqu'à **`~F(241B)`** sur `50,98 GiB` WSL2, ce qui inclut le jalon `F(100B)`). Le spill disque NVMe (`FULL_RAM(L>=1)` et modes compacts) commence au palier `F(250B)`.

## 2. Complexité asymptotique et frontières de bascule

Tous les régimes au-delà de $\mathcal{R}_0$ partagent la récurrence de doublage de Takahashi à 2 carrés purs ($O(\log N)$ étapes dont le coût forme une série géométrique dominée par le dernier doublage et le pas final à 1 produit en `fib`/`lucas` ou 2 produits en `pair`, soit $\Theta(M(N))$, voir [`TAKAHASHI_LUCAS.md`](TAKAHASHI_LUCAS.md)) :

1. **En processus ($\mathcal{R}_1$)** : `ShouldUseInproc` retient `inproc` dès que `--engine inproc` est demandé ou que `--engine auto` est actif avec $N_{\max} \le 50\,000\,000$ et `--leaf-limbs 0`. Les produits sont délégués à `math/big` (Karatsuba), ce qui évite le coût fixe d'initialisation d'un contexte CUDA et d'une session IPC JSONL v4. Pour `--engine inproc` au-delà de `50M`, une sonde RAM seule (`ProbeRAMOnly`, sans `nvidia-smi`) rejette *fail-closed* tout calcul excédant la RAM disponible (`ErrInprocRAMExceeded`).
2. **Feuille directe `15-smooth` ($\mathcal{R}_2$)** : complexité quasi-linéaire $O(L \log L)$ dans l'anneau modulaire RNS à 3 premiers 64 bits $(P_1, P_2, P_3)$ directement sur des limbes `uint64` (`limbBits = 64`, voir [`NTT_15SMOOTH_GARNER.md`](NTT_15SMOOTH_GARNER.md)). Sur un octave $[2^k, 2^{k+1}]$, les paliers `15-smooth` $M = r_0 \cdot 2^k$ ($r_0 \in \{1, 3, 5, 15\}$) découpent l'intervalle en $\{1, \frac{5}{4}, \frac{3}{2}, \frac{15}{8}, 2\}$ : ils abaissent le sur-rembourrage relatif maximal $(M - L)/L$ de **`+100 %`** (puissances de 2 pures, moyenne uniforme `38,6 %`, fraction rembourrée moyenne `25,0 %`) à **`+25 %`** au pire cas (moyenne uniforme **`10,0 %`**, moyenne log-uniforme `10,6 %`, fraction rembourrée moyenne `8,7 %`).
3. **Tuilage Toom-Cook et Out-of-Core ($\mathcal{R}_3$)** : décompose un opérande de $L$ limbes en une chaîne décroissante d'arités $k_1 \ge k_2 \ge \dots \ge k_d \in \{6, 5, 4, 3, 2\}$ ($1 \le d \le 4$) jusqu'à des feuilles $\le B_{\text{leaf}}$. Une étape `Toom-k` remplace $k^2$ produits par $2k - 1$ feuilles ($\Theta(L^{\log_k(2k-1)})$ en nombre de feuilles, de $\log_2 3 \approx 1{,}5850$ jusqu'à $\log_6 11 \approx 1{,}3383$), arbitré contre le volume d'E/S NVMe par `sysinfo.SolveOptimalToomChain` ([`OUT_OF_CORE_TOOM.md`](OUT_OF_CORE_TOOM.md)).

## 3. Jalons de référence : `[MESURÉ]` vs `[PROJETÉ]`

Conformément à la séparation épistémique stricte entre mesures réelles et projections analytiques (`PROTO-02`, voir [`../PERFORMANCE.md`](../PERFORMANCE.md)), les résultats mesurés sur matériel réel sont distingués des projections non encore consignées par `fibtitan campaign` :

| Jalon ($N$) | Statut | Régime & stratégie (`RTX 5080 16 GiB`, WSL2 `50,98 GiB`) | Temps | RAM pic | Disque pic |
|---:|---|---|---:|---:|---:|
| **`10B`** (`fib` / `pair`) | **`[MESURÉ]`** | $\mathcal{R}_2$ · `direct-15smooth` (`100%_RAM`) | `2,03 s` (`fib`) · `2,72 s` (`pair`) | `1,87 GiB` · `2,27 GiB` | `0 o` |
| **`100B`** (`fib`) | **`[MESURÉ]`** | $\mathcal{R}_3$ · `ooc-toom-ram` (`Toom-3`, `100%_RAM`, zéro disque) | `22,43–23,91 s` | `21,80 GiB` | `0 o` |
| **`500B`** (`fib`) | **`[MESURÉ]`** | $\mathcal{R}_3$ · `ooc-toom-incremental` (`SlabFile`) | `25 min 33,7 s` | `46,04 GiB` (`0` swap) | `80,82 GiB` (`0 o` résiduel) |
| **`1T`** (`fib`) | **`[MESURÉ]`** | $\mathcal{R}_3$ · `ooc-toom-incremental` (`Toom-[6,5]`, `SlabFile` `io_uring_direct`) | `57 min 18,3 s` mur (`cert.elapsed_ms = 60 min 12,4 s`) | `41,96 GiB` (`0` swap) | `161,64 GiB` (`0 o` résiduel, VHDX `100,19 %`) |
| **`1,5T` · `2T`** (`fib`) | **`[PROJETÉ]`** | $\mathcal{R}_3$ · `ooc-toom-incremental` (Profil A `C:`, `--compact off`) | `41–56 min` (@ `5 Go/s`) · `64–88 min` (@ `3 Go/s`) | `<= 45 GiB` | `262,7` · `350,2 GiB` |
| **`2,42T`** (`fib`) | **`[PROJETÉ]`** | $\mathcal{R}_3$ · `ooc-sb2-compact` (Profil A `C:`, `--compact sb2`) | `> 60 min` (local `0 CU`) | `<= 45 GiB` | `342,3 GiB` (`<= 395 GiB` avec checkpoint) |
| **`3,21T`..`4,39T`** (`fib`) | **`[PROJETÉ]`** | $\mathcal{R}_3$ · `off` / `sb2` (Profil B NVMe dédié `>= 1 To`) | `~2,3–5,5 h` local (`<= 60 min` VM NVMe `>= 5 Go/s`) | `<= 45 GiB` | `605,3`..`827,9 GiB` |

## 4. Choix du moteur, des modes compacts et du Milestone DAG

- **`--engine auto` (défaut recommandé)** : utilise `inproc` jusqu'à `50M` sans sonde matérielle coûteuse, puis sélectionne `cuda` si un GPU NVIDIA et `fibtitan-cuda` sont détectés, avec repli transparent vers `cpu` (`fibtitan-cpu`).
- **`--compact auto|off|sb2|sb3`** : en régime $\mathcal{R}_3$ sur disque, `off` privilégie le tuilage Toom-Cook pur ; `sb2` (`SB2x2`) et `sb3` (`SB3x3`) insèrent un niveau racine *Schoolbook* évalué diagonale par diagonale sans dilatation signée sur disque, repoussant le plafond atteignable sur le disque local Profil A (`~412 GiB` utiles) de `F(2T)` `[PROJETÉ]` jusqu'à **`F(2,42T)`** `[PROJETÉ]` (`342,3 GiB` transitoires, voir [`../PERFORMANCE.md`](../PERFORMANCE.md)).
- **`list` (`Milestone DAG`)** : lorsque plusieurs indices cibles sont demandés (`fibtitan list 100K,100_005,300K`), [`internal/dag/planner.go`](../../internal/dag/planner.go) (et son miroir C++ [`engines/common/dag_eval.hpp`](../../engines/common/dag_eval.hpp)) construit un graphe acyclique topologique exploitant `ADD_DELTA <= 64` et `TRIPLE` ($F(3k)$) pour éliminer les chaînes de doublage redondantes et libérer immédiatement les ancêtres non cibles (`FreeParents`).

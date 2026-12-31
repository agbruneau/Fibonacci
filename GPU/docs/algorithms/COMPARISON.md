# Comparatif des régimes et moteurs — FibTitan (`GPU/`)

## Vue d'ensemble

`FibTitan` aiguille chaque requête (`calc`, `list`, `plan`, `campaign`) de façon paresseuse sur **quatre régimes d'exécution** ($\mathcal{R}_0$ à $\mathcal{R}_3$) et **trois moteurs** (`inproc`, `fibtitan-cpu`, `fibtitan-cuda`), gouvernés par une source de vérité unique : `sysinfo.ShouldUseInproc` et `sysinfo.PlanExecution` ([`internal/sysinfo/plan.go`](../../internal/sysinfo/plan.go)).

| Régime | Plage d'indices ($N$) | Moteur sélectionné (`--engine auto`) | Pile arithmétique & E/S | Empreinte RAM / Disque |
|---|---|---|---|---|
| **$\mathcal{R}_0$** | $0 \le N \le 93$ (`fib`) ; $0 \le N \le 92$ (`lucas` / `pair`) | `inproc` (Go pur, `0` subprocess) | Boucle directe en registres `uint64` | `4 Kio` RAM · `0 o` disque (`< 1 ms`) |
| **$\mathcal{R}_1$** | $94 \le N \le 50\,000\,000$ (`auto`), ou forcé via `--engine inproc` | `inproc` (Go pur, `0` sonde `nvidia-smi`) | Takahashi à 2 carrés sur `math/big` + `Milestone DAG` (`list`) [[1]](../REFERENCES.md#ref-1) | `max(64 Kio, 6 × S_res)` (`×2` en `pair`) · `0 o` disque |
| **$\mathcal{R}_2$** | `parentLimbs <= LeafLimbs` (jusqu'à `~F(110B)` sur `1,50 GiB` feuille, plus haut sur `A100`/`H100`/`G4`) | `fibtitan-cuda` si GPU + binaire présents, sinon `fibtitan-cpu` | Feuille unique NTT `3×64` bits `15-smooth` (Winograd-3/5 + Bailey 4-step) + CRT Garner 192 bits [[4]](../REFERENCES.md#ref-4), [[5]](../REFERENCES.md#ref-5), [[7]](../REFERENCES.md#ref-7) | `100%_RAM` (`PeakDiskBytes = 0`, `22,43–23,91 s` à `100B` CUDA) |
| **$\mathcal{R}_3$** | `parentLimbs > LeafLimbs` jusqu'à $N = 2{,}5 \times 10^{18}$ (`MaxBitlen = 2^61`) | `fibtitan-cuda` (prioritaire) ou `fibtitan-cpu` | Tuilage Out-of-Core `Toom-2..6` + racines compactes `SB2x2`/`SB3x3` sur `SlabFile` (`io_uring` / `O_DIRECT` + `PUNCH_HOLE`) [[8]](../REFERENCES.md#ref-8), [[9]](../REFERENCES.md#ref-9) | Borné par `RAMAvail - 6 GiB` et `DiskFree - 35 GiB` · `0 o` résiduel (`D-08`) |

## Complexité asymptotique et frontières de bascule

Tous les régimes au-delà de $\mathcal{R}_0$ partagent la récurrence de doublage de Takahashi ($O(\log N)$ étapes dont le coût géométrique est dominé par le pas final) :

1. **En processus ($\mathcal{R}_1$)** : délègue les produits à `math/big` Go stdlib (Karatsuba), optimal sous `N = 50M` car il élimine le coût d'initialisation d'un contexte CUDA (`~150–300 ms`) et d'une session IPC.
2. **Feuille directe `15-smooth` ($\mathcal{R}_2$)** : complexité quasi-linéaire $O(L \log L)$ dans l'anneau RNS à 3 premiers 64 bits $(P_1, P_2, P_3)$ sans conversion de base (`limbBits = 64` direct). Les longueurs `15-smooth` $M = r_0 \cdot 2^k$ ($r_0 \in \{1, 3, 5, 15\}$) réduisent le sur-rembourrage moyen de `~25 %` (puissances de 2 pures) à **`< 6 %`**.
3. **Out-of-Core Toom-Cook ($\mathcal{R}_3$)** : décompose un produit de $L$ limbes en une chaîne décroissante d'arités $k_1 \ge k_2 \ge \dots \ge k_d \in \{6, 5, 4, 3, 2\}$ jusqu'à des feuilles de taille $\le B_{\text{leaf}}$. Une étape `Toom-k` remplace $k^2$ produits par $2k - 1$ évaluations feuilles ($\Theta(L^{\log_k(2k-1)})$ en nombre de feuilles, de $\log_2 3 \approx 1{,}585$ jusqu'à $\log_6 11 \approx 1{,}338$), arbitré contre le volume d'E/S NVMe par `sysinfo.SolveOptimalToomChain`.

## Choix du moteur et des modes compacts

- **`--engine auto` (défaut recommandé)** : utilise `inproc` jusqu'à `50M` sans sonde matérielle coûteuse, puis sélectionne `cuda` si un GPU NVIDIA et `fibtitan-cuda` sont détectés, avec repli transparent vers `cpu` (`fibtitan-cpu`).
- **`--compact auto|off|sb2|sb3`** : en régime $\mathcal{R}_3$, `off` privilégie la vitesse pure Toom-Cook ; `sb2` (`SB2x2`) et `sb3` (`SB3x3`) insèrent un niveau racine *Schoolbook* sans dilatation de sous-dalles signées, repoussant le plafond atteignable sur le disque local Profil A (`~412 GiB` utiles) de `F(2T)` jusqu'à **`F(2,42T)`** (`342,3 GiB` transitoires, voir [`../PERFORMANCE.md`](../PERFORMANCE.md)).
- **`list` (Milestone DAG)** : lorsque plusieurs indices cibles sont demandés (`fibtitan list 100K,100_005,300K`), [`internal/dag/planner.go`](../../internal/dag/planner.go) construit un graphe partagé exploitant `ADD_DELTA <= 64` et `TRIPLE` ($F(3k)$) pour éviter de recalculer des chaînes de doublage redondantes.

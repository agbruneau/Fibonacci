# Dossier 05 — PoC-3 (CUDA `sm_120` NTT 3×64 bits radix-5), PoC-4 (`Milestone DAG` Go) et décisions `GM-EXACT-01..12`

> **Auteur** : `algo-exact` · **Portée** : preuves de concept compilées et exécutées en local (`0 CU`) sur `NVIDIA GeForce RTX 5080 Laptop GPU` (`sm_120`, CUDA `13.0.88`, `14,69 Gio` VRAM libres / `15,92 Gio` totaux) et `Go 1.27.4` stdlib `0-dep`, tranchant définitivement les branches `GM-EXACT-01` à `GM-EXACT-12` pour [`docs/adr/0001-architecture.md`](../docs/adr/0001-architecture.md).
>
> **Étiquetage épistémique strict** : `[MESURÉ]` (mesures infrastructure de [`01-infrastructure-et-baselines.md`](01-infrastructure-et-baselines.md)), `[MESURÉ PoC]` (exécutions réelles PoC-3/PoC-4 sur cet hôte), `[VÉRIFIÉ]` (prouvé par oracle mathématique `GMP mpn_sqr` / `math/big` / `ProbablyPrime(0)` ou lu dans le code source), `[PROJETÉ]` (extrapolation analytique ancrée sur les débits `[MESURÉ PoC]` et `[MESURÉ]`).

---

## 1. PoC-3 — Noyau CUDA 13.0 `sm_120` NTT 3×64 bits radix-5 + Garner 192 bits + oracle GMP

### 1.1 Arbitrage empirique sur `sm_120` : Solinas vs Montgomery 64 bits (`GM-EXACT-01`)

Pour les 3 premiers vérifiés de [`02-algorithmes-exacts-100b.md`](02-algorithmes-exacts-100b.md) ($p_1 = 2^{64}-2^{32}+1$, $p_2 = 2^{64}-2^{40}+1$, $p_3 = 2^{64}-241\cdot 2^{32}+1$), un banc dédié (`nvcc -O3 -arch=sm_120 --ptxas-options=-v`, `0` octet de spill) a validé chaque routine contre `__uint128_t` sur `100 000` paires (incluant `0, 1, 2, p-1, p-2, 2^63, 2^63-1`) puis mesuré le débit ILP (`4` accumulateurs indépendants, `536,87M` op.) et la chaîne de latence stricte (`268,44M` op.) sur les 60 SMs de la RTX 5080 **[MESURÉ PoC]** :

| Premier & réduction PTX (`sm_120`) | Oracle `100k` | Registres (`k_verify`) | Débit ILP (`G-mulmod/s`) | Chaîne latence (`G-mulmod/s`) | Ratio vs Solinas 3-passes | Décision `GM-EXACT-01` |
|---|---|---:|---:|---:|---:|---|
| **`p1` Goldilocks PTX** | **PASS** | `14` | **`345,25`** | **`302,74`** | **`+18,6 %` vs Mont** | **RETENU pour $p_1$** |
| `p1` Montgomery 64b (`c_128`-safe) | PASS | `22` | `291,05` | `264,88` | `-15,7 %` vs Goldilocks | Écarté |
| `p2` Solinas 3-passes `mul.hi` | PASS | `16` | `207,78` | `193,29` | `1,00×` (baseline) | Écarté |
| `p2` Solinas shift-sub `(hi<<40)-hi` | PASS | `16` | `251,41` | `237,34` | `+21,0 %` | Écarté |
| **`p2` Montgomery 64b (`c_128`-safe)** | **PASS** | `22` | **`289,49`** | **`260,11`** | **`+39,3 %` (`+15,1 %` vs shift)** | **RETENU pour $p_2$** |
| `p3` Solinas 3-passes `mul.hi` | PASS | `16` | `193,11` | `194,36` | `1,00×` (baseline) | Écarté |
| **`p3` Montgomery 64b (`c_128`-safe)** | **PASS** | `22` | **`291,61`** | **`251,36`** | **`+51,0 %`** | **RETENU pour $p_3$** |

**Constantes Montgomery exactes ($-p^{-1} \bmod 2^{64}$)** **[VÉRIFIÉ]** :
- $p_2' = \texttt{0xfffffeffffffffff}$ (`P2_NINV`) ; $p_3' = \texttt{0xffffff0effffffff}$ (`P3_NINV`).
- Comme $p_j > 2^{63}$, $T + m\cdot p_j$ peut dépasser $2^{128}$ d'un bit (`c128 ∈ {0, 1}`) ; la réduction capture `c128` via `addc.u64` puis applique `c128 ? (res_hi + eps_j) : (res_hi >= p_j ? res_hi - p_j : res_hi)`, exact sur tout $[0, p_j-1]^2$.
- **Zéro conversion de domaine en NTT** : toutes les tables de twiddles (`c_omega_pow`, `d_tw_m`, constantes Winograd-5 et radix-3) sont pré-converties par $R = 2^{64} \bmod p_j$, tandis que les données `d_buf` demeurent en **domaine standard** ; chaque papillon `mul_mont(x, w·R)` reste en domaine standard, et le carré fusionné `mul_mont(mul_mont(v, v), invN_R2)` (avec $\text{invN\_R2} = N^{-1} R^2 \bmod p_j$) ramène exactement $v^2 N^{-1} \bmod p_j$ en domaine standard sans aucune passe `to_mont`/`from_mont`.

### 1.2 Papillon Winograd radix-5 et architecture 4-step `N = 5 · 2^k` sans transposition (`GM-EXACT-02`)

Pour $N = m\cdot 2^k = N_1 \cdot N_2$ ($m \in \{1, 3, 5\}$) avec $k_1 = \lfloor k/2 \rfloor$, $k_2 = k - k_1$, $N_1 = 2^{k_1} = c_1 c_2$ ($c_1, c_2 \le 128$ jusqu'à $5\cdot 2^{28}$ ; jusqu'à $c_1, c_2 \le 256$ ou 3 passes $32\times 32\times 32$ pour $k_1 = 15$ aux extensions $3\cdot 2^{30}$ / $3\cdot 2^{31}$), $m_{\text{row}} = 2^{k_2} = r_1 \cdot 1024$ et $N_2 = m\cdot m_{\text{row}}$ (avec `k_row_radix3_head` et `c_r3` `16 o` pour $\omega_3, \omega_3^2$ en Montgomery lorsque $m = 3$) :
- **Winograd 5-points** (`5` multiplications modulaires au lieu de `16` naïves, mêmes 4 constantes pour direct et inverse) **[VÉRIFIÉ]** :
  - Constantes : $c_0 = -1/4 \bmod p$, $c_1 = (\omega_5 + \omega_5^4 - \omega_5^2 - \omega_5^3)/4 \bmod p$, $d_1 = (\omega_5 - \omega_5^4)/2 \bmod p$, $d_2 = (\omega_5^2 - \omega_5^3)/2 \bmod p$.
  - Calcul : $t_1 = x_1+x_4$, $t_2 = x_2+x_3$, $t_3 = x_1-x_4$, $t_4 = x_2-x_3$, $t_5 = t_1+t_2$, $y_0 = x_0+t_5$, $u_{1,2} = x_0 + c_0 t_5 \pm c_1(t_1-t_2)$, $v_1 = d_1 t_3 + d_2 t_4$, $v_2 = d_2 t_3 - d_1 t_4$ ; direct : $y_{1,4} = u_1 \pm v_1$, $y_{2,3} = u_2 \pm v_2$ ; inverse : inversion du signe sur $v_1, v_2$.
- **Pipeline 4-step *in-place* (zéro transposition globale)** :
  1. `k_reduce_and_zero` : charge `[0..L-1]` (`x >= p ? x - p : x`, zéro dépaquetage 48 bits) et met `[L..N-1]` à zéro ;
  2. `k_ntt_col_sub` (Passes `1a` + `1b`) : tuiles coalescées de 16 colonnes en mémoire partagée (`len × 17 × 8 o`, zéro conflit de banque) ;
  3. `k_row_radix5_head` : twiddles inter-axes $\omega_N^{k_1 n_2}$ + Winograd-5 + twiddles radix-5 $\omega_{N_2}^{k_0 j_1}$ fusionnés en une passe ;
  4. `k_row_col` (`r1 > 1`, `32 × 8` threads, `stride = 33`) + aller-retour fusionné `k_row_sqr_roundtrip_1024` (DIF `1024` → carré $\cdot N^{-1}$ → DIT `1024` en `8,25 Kio` smem, zéro permutation bit-reverse) ;
  5. Passes inverses symétriques `k_row_col^-1` → `k_row_radix5_tail` → `k_ntt_col_sub^-1` (`1b` puis `1a`) ;
  6. `k_check_tail_zero` sur `[2L..N-1]` avant tout transfert D2H.

### 1.3 Validation bit-à-bit contre GMP `mpn_sqr` et sentinelle de queue (`[MESURÉ PoC]` / `[VÉRIFIÉ]`)

Le noyau complet (`p1` Goldilocks + `p2` Montgomery + `p3` Montgomery + Garner CRT 192 bits + propagation de retenues sur limbes naturels `uint64`) a été confronté bit à bit à `mpn_sqr` (GMP) sur la demi-longueur acyclique maximale $L = N/2$ :

| Taille NTT $N$ | Limbes $L$ (taille entrée) | Motif de test | Écarts vs GMP `mpn_sqr` | $p_1$ (ms) | $p_2$ Mont (ms) | $p_3$ Mont (ms) | Garner 1T (ms) | GMP `mpn_sqr` (ms) |
|---|---:|---|---:|---:|---:|---:|---:|---:|
| $5\cdot 2^{20}$ (`5,24M`) | `2 621 440` (`20,0 Mio`) | **`0xffffffffffffffff` × $L$** | **`0` (PASS)** | `1,62` | `1,17` | `1,29` | `64,2` | `506,5` |
| $5\cdot 2^{20}$ (`5,24M`) | `2 621 440` (`20,0 Mio`) | Aléatoire `uint64` | **`0` (PASS)** | `1,10` | `1,16` | `1,16` | `66,2` | `470,0` |
| $5\cdot 2^{22}$ (`20,97M`) | `10 485 760` (`80,0 Mio`, ~`F(1B)`) | **`0xffffffffffffffff` × $L$** | **`0` (PASS)** | `6,32` | `6,72` | `6,79` | `257,0` | `2 308,6` |
| $5\cdot 2^{22}$ (`20,97M`) | `10 485 760` (`80,0 Mio`, ~`F(1B)`) | Aléatoire `uint64` | **`0` (PASS)** | `6,32` | `6,97` | `6,79` | `262,3` | `2 203,8` |

- **Pire cas saturé `0xffffffffffffffff`** : démontre empiriquement l'absence de débordement CRT et de retenue 192 bits à la charge maximale $(2^{64 L} - 1)^2$ jusqu'à `10,49M` limbes (`116×` plus rapide que GMP sur le calcul GPU 3 premiers : `19,83 ms` vs `2 308,6 ms`).
- **Test de la sentinelle `k_check_tail_zero`** (sur $L_{\text{sub}} = N/2 - 4096$, queue de `8 192` limbes) : **`flag = 0`** sur convolution saine, **`flag = 1`** dès injection d'un seul bit à l'indice `N - 13` (**PASS**).

### 1.4 Balayage réel de débit RTX 5080 jusqu'à `N = 5 · 2^28` (`10,00 Gio`, échelle `100B`) **[MESURÉ PoC]**

Mesures directes en millisecondes et `G-papillons/s` ($2 N \log_2 N / t$) sur un seul tampon VRAM sur RTX 5080 (`14,69 Gio` libres) :

| Longueur $N$ (tampon VRAM) | $2 N \log_2 N$ | `p1` Goldilocks | `p2` Mont (`p2M`) | `p3` Mont (`p3M`) | `p2` Solinas (`p2S`) | `p3` Solinas (`p3S`) | Somme 3p (`p1+p2M+p3M`) | Débit harm. 3p | Sentinelle 20 % |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| $5\cdot 2^{20}$ (`0,04 Gio`) | `0,23 Gbfl` | `1,01 ms` (`230,7`) | `1,09 ms` (`214,3`) | `1,09 ms` (`214,7`) | `1,28 ms` (`183,4`) | `1,35 ms` (`173,5`) | `3,19 ms` | `220,1 Gb/s` | `0,01 ms` |
| $5\cdot 2^{22}$ (`0,16 Gio`) | `1,02 Gbfl` | `7,78 ms` (`131,1`) | `8,05 ms` (`126,7`) | `8,07 ms` (`126,4`) | `8,02 ms` (`127,2`) | `7,87 ms` (`129,6`) | `23,90 ms` | `128,1 Gb/s` | `0,05 ms` |
| $5\cdot 2^{24}$ (`0,62 Gio`) | `4,42 Gbfl` | `26,10 ms` (`169,2`) | `27,62 ms` (`159,9`) | `27,60 ms` (`160,0`) | `29,83 ms` (`148,0`) | `38,25 ms` (`115,5`) | `81,32 ms` | `162,9 Gb/s` | `0,24 ms` |
| **$5\cdot 2^{26}$ (`2,50 Gio`)** | `19,01 Gbfl` | **`111,68 ms`** (`170,2`) | **`121,31 ms`** (`156,7`) | **`124,65 ms`** (`152,5`) | `138,56 ms` (`137,2`) | `130,35 ms` (`145,8`) | **`357,64 ms`** | **`159,4 Gb/s`** | `0,78 ms` |
| **$5\cdot 2^{27}$ (`5,00 Gio`)** | `39,36 Gbfl` | **`229,06 ms`** (`171,8`) | **`241,97 ms`** (`162,6`) | **`256,79 ms`** (`153,3`) | `291,68 ms` (`134,9`) | `269,78 ms` (`145,9`) | **`727,82 ms`** | **`162,2 Gb/s`** | `1,70 ms` |
| **$5\cdot 2^{28}$ (`10,00 Gio`)** | `81,39 Gbfl` | **`493,39 ms`** (`165,0`) | **`514,44 ms`** (`158,2`) | **`510,05 ms`** (`159,6`) | `547,71 ms` (`148,6`) | `547,99 ms` (`148,5`) | **`1 517,88 ms`** | **`160,9 Gb/s`** | `3,40 ms` |

**Enseignements mesurés décisifs** :
1. Même dans la NTT 4-step complète majoritairement bornée par la bande passante GDDR7 (`790,5 Go/s`), **Montgomery 64b bat Solinas 3-passes** de `+6,5 %` sur $p_2$ (`514,44` vs `547,71 ms`) et `+7,4 %` sur $p_3$ (`510,05` vs `547,99 ms`) à `10,00 Gio` (et jusqu'à `+20,5 %` à `5,00 Gio` sur $p_2$), confirmant définitivement `GM-EXACT-01`.
2. Le débit soutenu sur `2,50–10,00 Gio` s'établit à **`159,4–162,2 G-papillons/s`** (`160,9 G-papillons/s` à `10,00 Gio`), soit **`1,81×` plus rapide** que l'ancrage conservateur `88,94 G-papillons/s` issu de `FibGPU` 2×48b (qui incluait le dépaquetage 48 bits et CRT/Carry CUB en VRAM).

### 1.5 Recalibration des projections `1B..100B` et renversement de verdict `C(ii-b)` vs `C(i)` (`GM-EXACT-05`)

En injectant les temps GPU **directement mesurés** à `5·2^26`, `5·2^27` et `5·2^28` dans le modèle PCIe mesuré du Dossier 01 (`28,65 Go/s`, `asyncEngineCount = 1`, recouvrement `85,5 %`, garde VRAM `13,51 Gio` sur `14,69 Gio` libres) **[PROJETÉ sur mesures PoC-3 + Dossier 01]** :

| Variante au pas final `50B → 100B` | VRAM totale (overhead `0,60 Gio` `[VÉRIFIÉ]`, garde `13,51 Gio`) | $T_{\text{GPU}}$ **[MESURÉ PoC]** | Sentinelle **[MESURÉ PoC]** | $T_{\text{PCIe}}$ (`28,65 Go/s`) | Temps mur `50B→100B` **[PROJETÉ]** |
|---|---:|---:|---:|---:|---:|
| **`C(ii-b)` Karatsuba $5\cdot 2^{27}$ (2-buf + `d_in` demi-opérande)** | **`12,62 Gio`** (`10,00+2,02+0,60`, OK, +`0,89 Gio`) | `4,367 s` (`6 × 727,82 ms`) | `0,031 s` | `3,180 s` (recouvert `85,5 %`) | **`5,09 s` (`4,40+0,46+0,23`)** |
| **`C(i)` Direct $5\cdot 2^{28}$ (1-buf, `d_in` hôte)** | **`10,60 Gio`** (`10,00+0,60`, OK, +`2,91 Gio`) | `3,036 s` (`2 × 1 517,88 ms`) | `0,020 s` | `2,726 s` (sérialisé) | **`5,78 s` (`3,036+0,020+2,726`)** |
| **`C(iii)` Bailey hors-VRAM (tuiles)** | **`<= 2,20 Gio`** (OK, +`11,31 Gio`) | `3,036 s` | `0,020 s` | `11,721 s` (recouvert `85,5 %`) | **`13,00 s` (`11,72+0,44+0,04+0,80`)** |

**Découverte majeure de PoC-3 (`GM-EXACT-05`)** : la vitesse réelle `sm_120` (`160,9 G-papillons/s`) ramène le calcul GPU de `C(i)` à `3,04 s` face à `2,73 s` de PCIe sérialisé, portant le seuil de bascule PCIe entre `C(ii-b)` et `C(i)` à **`B* = 43,5 Go/s`** (contre `23,6 Go/s` avant PoC-3). Comme notre hôte mesure `28,65 Go/s < 43,5 Go/s`, **`C(ii-b)` double-tamponné repasse en tête (`5,09 s` vs `5,78 s`, `-12,0 %`)** ! Avec l'overhead CUDA unifié à `0,60 Gio` (`[VÉRIFIÉ]` : `C(ii-b) = 12,62 Gio`, `C(i) = 10,60 Gio`), la politique normative `GM-EXACT-05` (paliers locaux `J2`–`J4`, étendue aux 6 sous-paliers `C(0)`/`C(i)+` en `J5` par `GM-COLAB-09`) fixe les seuils automatiques selon `V_budget = min(0,92·free, free - 1 Gio)` :
- `V_budget >= 13,0 Gio` (`[13,0, 15,5) Gio` en `J5` ; cas nominal de cet hôte : `13,51 Gio`) → **`C(ii-b)`** (`12,62 Gio`, `5,09 s`) ;
- `11,0 <= V_budget < 13,0 Gio` → **`C(i)`** (`10,60 Gio`, `5,78 s`) ;
- `V_budget < required_in_vram(N)` (`< 11,0 Gio` à `100B`) → **`C(iii)` Bailey** (`<= 2,20 Gio`, `13,00 s` à `100B`, extensible `250B+` sur GPU `16 Gio` sans bloquer `250B`/`500B` in-VRAM sur GPU `80 Gio`).

**Tableau consolidé `Milestone DAG` recalibré sur PoC-3 (`fibcpugpu list 1B,10B,50B,100B`)** **[PROJETÉ]** :

| Étape du DAG | Mode VRAM | $T_{\text{étape}}$ (`C(ii-b)`) | Cumul `0 → jalon` | $T_{\text{étape}}$ (`C(i)`) |
|---|---|---:|---:|---:|
| `0 → 1B` (Takahashi) | 100 % in-VRAM (`< 0,5 Gio`) | `0,04 s` | `0,04 s` | `0,04 s` |
| `1B → 5B` (Quintupling $P_{\text{hi}}$) | 100 % in-VRAM (`< 1,5 Gio`) | `0,21 s` | `0,25 s` | `0,21 s` |
| `5B → 10B` (Doubling) | 100 % in-VRAM (`< 3,0 Gio`) | `0,27 s` | **`0,52 s`** | `0,27 s` |
| `10B → 50B` (Quintupling $P_{\text{hi}}$, `2,48 s` GPU + `2,00 s` PCIe recouvert) | 2-buf (`7,5–10,0 Gio`) | `2,92 s` | **`3,44 s`** | `2,92 s` |
| `50B → 100B` (Doubling) | `12,62 Gio` (`C(ii-b)`) / `10,60 Gio` (`C(i)`) `[VÉRIFIÉ]` | **`5,09 s`** | **`8,53 s`** | `5,78 s` |
| **Total DAG calcul + PCIe** | **Pic `12,62 Gio` (`C(ii-b)`) / `10,60 Gio` (`C(i)`)** | **`8,53 s`** | — | **`9,22 s`** |
| *Comparaison : 4 Takahashi indépendants (`1B=0,04`, `10B=0,52`, `50B=3,29`)* | *Même moteur sans DAG* | *`12,23 s` (`-30,3 %`)* | — | *`12,92 s` (`-28,6 %`)* |
| **Total wall-to-wall estimé (+ `SHA-NI` / `PROOF` / NVMe `13,97 Go`)** | **Page cache (`6,06 Go/s`) / `O_DIRECT+fsync` (`1,68 Go/s`)** | **`~11–13 s` (cache) / `~12–15 s` (`fsync`)** | — | **`~12–14 s` / `~13–16 s`** |

*(Note sur la politique RAM `31 Gio` par défaut vs `.wslconfig 52 Gio` : en mode adaptatif `"spill-odirect"` validé par PoC-2 dans [`04-poc-architecture-et-contrats.md`](04-poc-architecture-et-contrats.md), le pic RAM tombe à **`20,72 Gio`**. Alors que `+2,31 s` dans `04` §3.2 supposait `C(i)` pré-PoC-3 à `1,37 s`/premier, le recalibrage sur `C(ii-b)` à `5,09 s` (`~0,85 s`/premier) avec les débits PoC-2 mesurés donne **`+2,41 s`** sur fichier spill **pré-alloué par `posix_fallocate`** (`5,24 Go/s` écriture / `5,49 Go/s` lecture : `0,00 + 0,81 + 0,79 + 0,73 + 0,08` → **`7,50 s`** au pas `50B→100B` et **`10,94 s`** sur le DAG complet), et **`+3,74 s`** sur fichier neuf non pré-alloué (`3,39 Go/s` écriture : `0,43 + 1,71 + 0,79 + 0,73 + 0,08` → `8,83 s` `50B→100B` et **`12,27 s`** DAG, dans `[+1,4..+6,1 s]`). La pré-allocation `posix_fallocate` du fichier spill est donc recommandée/normative.)*

---

## 2. PoC-4 — Planificateur et exécuteur `Milestone DAG` en Go stdlib (`0-dep`)

### 2.1 Algorithme vérifié et piège `n = 93` corrigé

Le planificateur Go 1.27.4 stdlib (`0` dépendance tierce) exécute : (1) déduplication, tri croissant et génération de `OrderMap` ; (2) construction de l'univers candidat (préfixes binaires $\lfloor n/2^d \rfloor$ + tous les relais `5`-lisses $s\cdot 2^a 3^b 5^c$ entre paires cibles $s \mid t$ avec $t/s$ `5`-lisse) ; (3) programmation dynamique incrémentale par cible croissante (les nœuds déjà épinglés ont un coût résiduel nul) arbitrant `DOUBLE(2k)`, `DOUBLE_ADD1(2k+1)`, `ADD_DELTA(+Δ <= 64)`, `TRIPLE(3k)` et `QUINTUPLE(5k, Phi)` en papillons $N\log_2 N$ ; (4) ordonnancement topologique à comptage de références (*liveness*) avec libération immédiate de chaque parent dès `refCnt == 0` (`assert len(refCnt) == 0` en sortie).

**Piège réel capturé et verrouillé par PoC-4 (`IA-R5`)** : pour `n = 93`, $F(93) = 12\,200\,160\,415\,121\,876\,738 < 2^{64}$, mais $F(94) > 2^{64}-1$. Calculer $L(93) = 2 F(94) - F(93)$ en `uint64` provoque un débordement silencieux (détecté immédiatement par notre test `edge-cases[3]`). L'initialisation normative `smallPair(n <= 93)` calcule donc $(F(n-1), F(n))$ en `uint64` (strictement sans débordement jusqu'à `n = 93`) puis $L(n) = F(n) + 2 F(n-1)$ en multi-précision (2 limbes pour `n ∈ {92, 93}`).

### 2.2 Parité bit-à-bit contre oracle indépendant `math/big` + Cassini **[MESURÉ PoC]**

| Suite de test (`go test -v`, `0,34 s`) | Entrée demandée | Nœuds DAG | `MaxLiveNodes` | Raccourcis activés | Parité $F(n)$, $F(n-1)$ & Cassini |
|---|---|---:|---:|---|---|
| `decimal-1k-100k` | `1000, 10000, 50000, 100000` | `14` | `3` | `QUINTUPLE(5k,Phi)` + `DOUBLE(2k)` | **PASS (4/4 exact)** |
| `unsorted` | `100000, 1000, 10000` | `14` | `3` | Idem + restitution ordre exact `[100k, 1k, 10k]` | **PASS (3/3 exact)** |
| `duplicates` | `1000, 1000, 5000` | `8` | `3` | `1000` calculé 1×, émis 2× + `QUINTUPLE` | **PASS (3/3 exact)** |
| `edge-cases` | `0, 1, 2, 93, 94` | `6` | `2` | `SMALL(0..93)` + `DOUBLE(47→94)` | **PASS (5/5 exact)** |
| `primes-and-triples` | `97, 101, 1009, 3027, 10007, 10037, 99991` | `29` | `5` | `TRIPLE(1009→3027)` + `ADD_DELTA(10007→10037, +30)` | **PASS (7/7 exact)** |

### 2.3 Trace exacte produite sur `{1B, 10B, 50B, 100B}` **[VÉRIFIÉ]**

Le planificateur génère exactement **`29` nœuds**, **`MaxLiveNodes = 2`**, **`TotalElem = 11,090G`** et **`TotalBfly = 322,62G`** (concordance au centième près avec le Dossier 02) :

| Indices DAG | Nœuds $N$ | Opération | Parent | Cible | `outDeg` | Éléments NTT (1p) | Papillons $N\log_2 N$ (1p) |
|---|---|---|---:|---|---:|---:|---:|
| `[00]` | `59` | `SMALL` | `0` | non | `1` | `0` | `0` |
| `[01..23]` | `119 → 500 000 000` (23 pas binaires) | `DOUBLE` / `DOUBLE_ADD1` | chaîne | non | `1` | `0,050G` | `1,087G` |
| **`[24]`** | **`1 000 000 000` (`1B`)** | `DOUBLE(2k)` | `500 000 000` | **oui** | `1` | `0,050G` | `1,187G` |
| `[25]` | `5 000 000 000` (`5B`) | `QUINTUPLE(5k,Phi)` | `1 000 000 000` | non | `1` | `0,453G` | `11,363G` |
| **`[26]`** | **`10 000 000 000` (`10B`)** | `DOUBLE(2k)` | `5 000 000 000` | **oui** | `1` | `0,537G` | `14,496G` |
| **`[27]`** | **`50 000 000 000` (`50B`)** | `QUINTUPLE(5k,Phi)` | `10 000 000 000` | **oui** | `1` | `4,631G` | `131,700G` |
| **`[28]`** | **`100 000 000 000` (`100B`)** | `DOUBLE(2k)` | `50 000 000 000` | **oui** | `0` | `5,369G` | `162,790G` |
| **Total** | **29 nœuds (`MaxLiveNodes = 2`)** | — | — | **4** | — | **`11,090G`** | **`322,623G`** |

---

## 3. Résolution normative des branches `/grill-me` (`GM-EXACT-01` à `GM-EXACT-12`)

Toutes les décisions suivantes sont **définitives** (aucune alternative laissée ouverte dans [`docs/adr/0001-architecture.md`](../docs/adr/0001-architecture.md)).

| ID | Décision tranchée | Justification chiffrée / normative |
|---|---|---|
| **`GM-EXACT-01`** | **Réduction modulaire `sm_120`** : Goldilocks PTX pour $p_1$ ; **Montgomery 64b `c_128`-safe** avec twiddles pré-convertis ($w\cdot R \bmod p$) et données en domaine standard pour $p_2, p_3$. | `[MESURÉ PoC]` : `p1` `345,25` (`+18,6 %`), `p2` `289,49` (`+39,3 %` micro, `+6,5–20,5 %` NTT), `p3` `291,61` (`+51,0 %` micro, `+7,4 %` NTT), zéro passe de conversion. |
| **`GM-EXACT-02`** | **Papillons radix-5/radix-3 & 4-step** : Winograd 5-points (`5` mulmods, $c_0=-1/4, c_1, d_1, d_2$) + noyau radix-3 (`k_row_radix3_head`, `c_r3` `16 o`), $N_1 = 2^{\lfloor k/2 \rfloor} = c_1 c_2$ ($c_1, c_2 \le 128$ jusqu'à $5\cdot 2^{28}$ ; $\le 256$ ou $32\times 32\times 32$ à $3\cdot 2^{30}$/$3\cdot 2^{31}$), $N_2 = m\cdot 2^{\lceil k/2 \rceil} = m\cdot r_1\cdot 1024$, roundtrip fusionné `1024` en `8,25 Kio` smem. | `[MESURÉ PoC]` : `0` écart vs GMP `mpn_sqr` sur `10,49M` limbes saturés `0xffffffffffffffff` et `160,9 G-papillons/s` soutenus à `10,00 Gio`. |
| **`GM-EXACT-03`** | **Twiddles hybrides dynamiques (zéro recalcul global)** : table `__constant__` base-256 `c_omega_pow[2][4][256]` (**`16 384 o`**) + `c_r5` (**`40 o`**) + `c_r3` (**`16 o`**) + table 1D VRAM allouée dynamiquement `d_tw_m[m_row/2]` (**`65 536 o`** jusqu'à $5\cdot 2^{28}$, **`131 072 o`** à $3\cdot 2^{30}$, **`262 144 o`** à $3\cdot 2^{31}$). | Total exact `[VÉRIFIÉ]` : **`81 960` octets (`80,04 Kio`)** en mode radix-5 jusqu'à `100B` (`+16 o` `c_r3` ; `147 496 o` à `250B`, `278 568 o` à `500B`), 100 % résidente L2/constante. |
| **`GM-EXACT-04`** | **Sentinelle GPU de nullité de queue** : noyau obligatoire `k_check_tail_zero` sur `[2L..N-1]` après chaque NTT inverse, avant D2H des `2L` limbes utiles. Tout drapeau non nul avorte immédiatement en **code `3`**. | `[MESURÉ PoC]` : `0,78 ms` (`5·2^26`), `1,70 ms` (`5·2^27`), `3,40 ms` (`5·2^28`) ; détection déterministe d'une faute 1 bit vérifiée. |
| **`GM-EXACT-05`** | **Sélection automatique VRAM (`J2`–`J4`, étendue aux 6 sous-paliers par `GM-COLAB-09` en `J5`)** sur `V_budget = min(0,92·free, free - 1 Gio)` (overhead `0,60 Gio` `[VÉRIFIÉ]`) : `>= 13,0 Gio` (`[13,0, 15,5)` en `J5`) → **`C(ii-b)`** (`12,62 Gio`, `5,09 s`) ; `[11,0, 13,0)` → **`C(i)`** (`10,60 Gio`, `5,78 s`) ; `V_budget < required_in_vram(N)` (`< 11,0 Gio` à `100B`) → **`C(iii)` Bailey** (`<= 2,20 Gio`, `13,00 s` à `100B`, extensible `250B+`). | `[MESURÉ PoC]` / `[VÉRIFIÉ]` : seuil PCIe réel $B^* = 43,5\text{ Go/s} > 28,65\text{ Go/s}$ hôte ; `C(ii-b)` gagne `-12,0 %` sur cet hôte (`12,62 < 13,51 Gio`). |
| **`GM-EXACT-06`** | **Politique RAM hôte adaptative (alignée `GM-SYS-02` PoC-2)** : `MemAvailable >= 33 Gio` (`.wslconfig memory=52GB` ou Windows natif) → `"ram"` (`28,80 Gio`, `+0,00 s`) ; `23 Gio <= MemAvailable < 33 Gio` (WSL2 `31,03 Gio` par défaut) → `"spill-odirect"` avec **pré-allocation `posix_fallocate`** (éviction `c` + streaming `S_a`, pic **`20,72 Gio`**, surcoût recalibré sous `C(ii-b)` : **`+2,41 s`** pré-alloué / **`+3,74 s`** fichier neuf, vs `+2,31 s` sur `C(i)` pré-PoC-3) ; `< 23 Gio` → pré-vol `exit 4`. | Permet à `F(100B)` de fonctionner **sans `.wslconfig` obligatoire** (`10,94 s` DAG avec `posix_fallocate`, `12,27 s` fichier neuf) tout en conservant le plein débit (`8,53 s`) dès `>= 33 Gio` libres. |
| **`GM-EXACT-07`** | **Contrat du planificateur `Milestone DAG`** : `MaxSmallN = 93` (sans calculer `F(94)` en `uint64`), `MaxAddDelta = 64`, `MinMultBase = 32`, relais `5`-lisses + trie binaire + DP papillons `{2^a, 3·2^a, 5·2^a}` + comptage de références *liveness*. | `[MESURÉ PoC]` : `5/5` suites `PASS` contre `math/big` et Cassini ; `29` nœuds / `MaxLiveNodes = 2` sur `{1B, 10B, 50B, 100B}`. |
| **`GM-EXACT-08`** | **Restitution d'ordre & doublons en `list`** : voir § 3.1 ci-dessous (`--format none`/`sci` toujours en ordre exact ; `--format bin` `-o` seekable via offsets Binet + `pwrite` ; `stdout` non seekable limité à monotone ou spool `<= 256 Mio`, sinon `exit 2`). | Zéro réordonnancement silencieux, zéro OOM sur pipe non seekable, zéro recalcul sur doublons. |
| **`GM-EXACT-09`** | **Protocole IPC JSONL `protocol_version = 3` multi-jalons** : machine à états stricte `INIT` → (`COMMIT_ITEM` → `CHALLENGE_ITEM` → `PROOF_ITEM`)* → `DONE` (`< 2 048 o`/ligne, mesuré `1 063 o`/jalon). Voir § 3.2. | Étend proprement `FibGPU` v2 (monojalon) aux DAG multi-jalons sans rompre la borne `< 2 Ko` ni la non-tautologie. |
| **`GM-EXACT-10`** | **Table exacte des `39` `FORBIDDEN_PRIMES`** : `36` `FibGPU` (incluant déjà $p_1$ en `[0]`) + $p_2$ `[36]` + $p_3$ `[37]` + $10^9+7$ `[38]` (`mod-stream` `C5`). Voir § 3.3. | `[VÉRIFIÉ]` : 39/39 premiers exacts et deux à deux distincts (évite le doublon silencieux de $p_1$ dans `36 + 3`). |
| **`GM-EXACT-11`** | **Garde limbe de tête pré-`COMMIT` & atomicité post-`PROOF`** : vérification du limbe de tête normalisé contre `bitlen` Binet avant `COMMIT_ITEM` (`exit 3` sur divergence) ; écriture dans `<dir>/.fibcpugpu-<pid>-<rand>.tmp` puis `rename()` + `fsync(parent_dir)` **uniquement après** `PROOF_ITEM` validé pour tous les jalons. | Empêche l'exposition de tout fichier `.fibc` corrompu ou tronqué (jusqu'à `13,97 Go`), y compris sous `SIGINT`/timeout. |
| **`GM-EXACT-12`** | **Budget consolidé `FibCPUGPU`** : `1B..100B` exacts (`13,9716 Go`) en **`8,53 s` calcul+PCIe** (`10,94 s` en `"spill-odirect"` `posix_fallocate` / `12,27 s` fichier neuf, `~11–15 s` wall en mode RAM), `0 CU`, `12,62 Gio` VRAM (`< 13,51 Gio` `[VÉRIFIÉ]`), `28,80 Gio` RAM (`20,72 Gio` en `"spill-odirect"`), probabilité d'erreur non détectée $P_{\text{miss}} \le 1{,}60 \times 10^{-64}$ à `100B` ($\le 1{,}60 \times 10^{-72}$ jusqu'à `10B` `[VÉRIFIÉ]`). | 100 % ancré sur PoC-2/PoC-3/PoC-4 et mesures matérielles réelles. |

---

### 3.1 Spécification normative `GM-EXACT-08` — Ordre et doublons en mode `list`

1. **`--format none` et `--format sci`** : les sorties sont de taille $O(1)$ par jalon (`< 128 o`). Le moteur exécute le DAG en ordre topologique optimal, conserve les métadonnées/chaînes `sci` des jalons uniques en mémoire (`O(|UniqueSorted|)`), puis restitue la sortie strictement dans l'ordre `Requested[0..m-1]` (chaque doublon est ré-émis à partir du résultat en cache sans recalcul).
2. **`--format bin` (`"FIBC"` v1 multi-trames) vers fichier seekable (`-o <chemin>`)** :
   - Avant le calcul, l'orchestrateur pré-calcule par Binet `120` décimales (exact pour tout $n \le 10^{12}$, vérifié contre le limbe de tête avant `COMMIT_ITEM`) la taille exacte `24 + 8·L(n_j)` de chaque slot demandé `j = 0..m-1`, puis l'offset cumulé `off[j]` dans le fichier temporaire `<dir>/.fibcpugpu-<pid>-<rand>.tmp` (`ftruncate` ou `fallocate` pré-alloué).
   - Dès qu'un jalon unique `u` est produit, sa trame est écrite via `pwrite` à tous les offsets `off[j]` tels que `OrderMap[j] == u` (si un indice apparaît plusieurs fois, la première occurrence est écrite en flux pendant $p_3$ puis copiée via `copy_file_range` / lecture-écriture séquentielle vers les slots dupliqués). Pic RAM additionnel : **`O(1)`**.
3. **`--format bin` vers `stdout` non seekable (pipe)** :
   - Si `Requested` est **monotone non décroissant** (ex. `1B,10B,50B,100B`, éventuellement avec doublons consécutifs `1000,1000,5000`), le DAG émet en streaming direct dans l'ordre croissant (doublons consécutifs ré-émis avant libération du tampon).
   - Si `Requested` est **non monotone** sur un pipe non seekable : si la somme des tailles des trames à retenir avant émission est **`<= 256 Mio`**, elles sont tamponnées en RAM puis émises dans l'ordre exact `Requested` ; si elle dépasse **`256 Mio`**, la CLI refuse immédiatement avant calcul en **code `2`** (usage invalide) avec message explicite demandant `-o <fichier>` ou `--sorted`.

---

### 3.2 Spécification normative `GM-EXACT-09` — Machine à états IPC JSONL `protocol_version = 3`

Transport : lignes JSON compactes UTF-8 terminées par `\n` (`LF`), strictement **`<= 2 048` octets/ligne** sur `stdin`/`stdout` (zéro octet hors JSON sur `stdout`, diagnostics sur `stderr`). Les entiers 64 bits pouvant dépasser $2^{53}$ (`primes`, `fn_mod_p`, `fnm1_mod_p`) sont encodés en chaînes décimales ASCII `^[0-9]+$`.

```mermaid
stateDiagram-v2
    [*] --> WAIT_INIT : Orchestrateur lance worker
    WAIT_INIT --> ITEM_LOOP : Worker -> INIT (<= 2048 o)
    ITEM_LOOP --> WAIT_CHALLENGE : Worker -> COMMIT_ITEM (idx, n, bitlen, sha256, sci, step_op)
    WAIT_CHALLENGE --> WAIT_PROOF : Orch valide Binet + top_limb -> CHALLENGE_ITEM (8 premiers [2^62,2^63))
    WAIT_PROOF --> ITEM_LOOP : Worker -> PROOF_ITEM (16 résidus, cassini_ok, step_check_ok, tail_zero_ok) [idx < m-1]
    WAIT_PROOF --> WAIT_DONE : Orch valide 16 résidus + Cassini [idx == m-1]
    WAIT_DONE --> ATOMIC_COMMIT : Worker -> DONE (items_verified == m)
    ATOMIC_COMMIT --> [*] : rename(.tmp -> dest) + fsync(dir) -> exit 0
```

**Schémas JSON normatifs et tailles mesurées PoC-4** (`protocol_version = 3`) :
1. **`INIT`** (worker → orchestrateur, `<= 2 048 o` quelle que soit la taille de `list --stdin` grâce au plan DAG déporté sur disque `--plan <tmp.json>` `0600 O_EXCL`) :
   `{"type":"INIT","protocol_version":3,"engine":"cuda-3p64","mode":"dag-list","item_count":4,"plan_sha256":"<64 hex>"}` *(sur un jalon unique ou une courte liste sans `--plan`, `"targets"` `omitempty` de `<= 16` éléments reste optionnel et `<= 2 048 o`)* ;
2. **`COMMIT_ITEM`** (worker → orchestrateur, **`298 o`** mesurés à `P = 34`, émis **avant** lecture de `CHALLENGE_ITEM`) :
   `{"type":"COMMIT_ITEM","protocol_version":3,"item_index":3,"n":100000000000,"bitlen":69424191362,"num_limbs":1084752991,"step_op":"DOUBLE(2k)","sha256":"<64 hex>","sci":"<O(1)>","compute_ms":5086.120}`
   - Pour `calc` (jalon unique), `item_count = 1`, `item_index = 0` — même protocole unifié sans code dupliqué.
3. **`CHALLENGE_ITEM`** (orchestrateur → worker, **`249 o`** mesurés) :
   `{"type":"CHALLENGE_ITEM","protocol_version":3,"item_index":3,"primes":["p0",...,"p7"]}`
   - 8 premiers distincts tirés uniformément par rejet (`crypto/rand`) dans $[2^{62}, 2^{63})$ hors des `39` `FORBIDDEN_PRIMES`, re-validés côté worker par Miller–Rabin déterministe à 7 bases (rejet `exit 2` si invalide/composé).
4. **`PROOF_ITEM`** (worker → orchestrateur, **`516 o`** mesurés) :
   `{"type":"PROOF_ITEM","protocol_version":3,"item_index":3,"fn_mod_p":[...],"fnm1_mod_p":[...],"cassini_ok":true,"step_check_ok":true,"tail_zero_ok":true,"verify_ms":142.350}`
   - `step_check_ok` vérifie l'identité du dernier pas (`DOUBLE`, `DOUBLE_ADD1`, `TRIPLE`, `QUINTUPLE`, ou `ADD_DELTA`) modulo $p_{\text{int}} = 2^{61}-1$ ; `tail_zero_ok` certifie `0` bit non nul sur toutes les sentinelles GPU `[2L..N-1]` du jalon.
   - **Total par jalon** (`COMMIT_ITEM + CHALLENGE_ITEM + PROOF_ITEM`) : **`1 063` octets** (`< 2 048 o` garantis).
5. **`DONE`** (worker → orchestrateur, **`110 o`** exacts `\n` inclus) :
   `{"type":"DONE","protocol_version":3,"items_verified":4,"total_compute_ms":8530.120,"total_verify_ms":221.456}`
6. **Règles d'échec** : toute ligne `> 2 048 o`, champ inconnu/manquant, désynchronisation `item_index`, `cassini_ok == false`, `step_check_ok == false`, `tail_zero_ok == false`, ou discordance `FastDoublingModPairUint64` côté orchestrateur entraîne la suppression immédiate du fichier temporaire `.tmp` et la sortie en **code `3`**.

---

### 3.3 Table normative et vérifiée des `39` `FORBIDDEN_PRIMES` (`GM-EXACT-10`) **[VÉRIFIÉ]**

**Découverte de déduplication** : $p_1 = 2^{64}-2^{32}+1$ (`18446744069414584321`) figure déjà à l'indice `[0]` des `36` `FORBIDDEN_PRIMES` de `FibGPU` ([`FibGPU/engines/cuda/include/protocol.hpp`](../../FibGPU/engines/cuda/include/protocol.hpp#L16-L53)). L'union stricte `FORBIDDEN_FIBGPU ∪ {p1, p2, p3}` ne compte donc que `38` premiers distincts. Pour obtenir **`39` premiers strictement distincts** couvrant l'intégralité des moteurs de `FibCPUGPU` par défense en profondeur, la table inclut en `[38]` le premier canonique `1000000007` ($10^9+7$) du moteur `C5` `mod-stream`. Tous les `39` éléments sont vérifiés premiers exacts (`big.Int.ProbablyPrime(0)`) et deux à deux distincts par PoC-4 :

| Indice | Valeur décimale exacte | Origine / rôle interne |
|---:|---:|---|
| `[0]` | `18446744069414584321` | $p_1 = 2^{64} - 2^{32} + 1$ — Goldilocks (`FibGPU` + `FibCPUGPU` `cuda-3p64`) |
| `[1]` | `18446744056529682433` | $P_2^{\text{old}} = 2^{64} - 2^{34} + 1$ (`FibGPU` `cuda-ntt`) |
| `[2]` | `2305843009213693951` | $p_{\text{int}} = 2^{61} - 1$ (auto-contrôle `step_check_ok` + `C5` `mod-stream`) |
| `[3..13]` | `6597069766657`, `39582418599937`, `46179488366593`, `50577534877697`, `79164837199873`, `96757023244289`, `171523813933057`, `215504279044097`, `217703302299649`, `255086697644033`, `263882790666241` | FLINT `fft_small` (1–11 sur 33) |
| `[14..24]` | `310062279032833`, `321057395310593`, `340848604610561`, `409018325532673`, `420013441810433`, `435406604599297`, `448600744132609`, `474989023199233`, `505775348776961`, `560750930165761`, `600333348765697` | FLINT `fft_small` (12–22 sur 33) |
| `[25..35]` | `659706976665601`, `699289395265537`, `815837627809793`, `837827860365313`, `864216139431937`, `868614185943041`, `910395627798529`, `1013749720809473`, `1022545813831681`, `1086317488242689`, `1108307720798209` | FLINT `fft_small` (23–33 sur 33) |
| `[36]` | `18446742974197923841` | $p_2 = 2^{64} - 2^{40} + 1$ — Solinas pur (`FibCPUGPU` `cuda-3p64`) |
| `[37]` | `18446743038622433281` | $p_3 = 2^{64} - 241\cdot 2^{32} + 1$ — pseudo-Solinas (`FibCPUGPU` `cuda-3p64`) |
| `[38]` | `1000000007` | $p_{\text{stream}} = 10^9 + 7$ (`FibCPUGPU` `C5` `mod-stream`) |

---

### 3.4 Garde pré-`COMMIT` et atomicité des exports `"FIBC"` v1 (`GM-EXACT-11`)

1. **Streaming LSW-first + contrôle de tête pré-`COMMIT`** : durant la passe $p_3$ de $c^2$, Garner+Takahashi émet les limbes de $F(n)$ dans l'ordre LSW-first (`i = 0 .. L-1`) directement dans le fichier temporaire `<dir>/.fibcpugpu-<pid>-<rand>.tmp` et le hasher `SHA-NI` initialisé avec l'en-tête 24 octets prédit par Binet `120` décimales. À l'émission du dernier limbe normalisé `top_limb = F(n)[L-1]`, le worker vérifie `top_limb != 0` et `64*(L-1) + bitlen(top_limb) == predicted_bitlen` (ainsi que la nullité de tout limbe `>= L`). Toute discordance avorte avant `COMMIT_ITEM` (`exit 3`, suppression de `.tmp`).
2. **Renommage atomique post-`PROOF`** : le fichier `.tmp` est synchronisé (`fsync` si mode durable, ou `close` propre), mais **jamais** exposé au chemin final avant réception et validation complète de `PROOF_ITEM` pour **tous** les jalons (`DONE`). L'orchestrateur exécute alors `os.Rename(tmpPath, destPath)` suivi d'un `fsync` sur le répertoire parent. En cas d'erreur, de timeout, de `SIGINT`/`SIGTERM` ou d'échec de preuve, le `defer` supprime `<dir>/.fibcpugpu-<pid>-<rand>.tmp` : **0 octet partiel ou non prouvé n'est jamais visible sur le chemin cible**.

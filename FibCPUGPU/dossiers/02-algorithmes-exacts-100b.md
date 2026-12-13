# Dossier 02 — Algorithmes exacts 1B → 100B en local (`0 CU`)

> **Auteur** : `algo-exact` · **Portée** : dimensionnement binaire exact, `Milestone DAG` (Doubling + Quintupling), architectures de multiplication géante (`50B`, `100B`, `250B+`) sous `63,4 Gio` DDR5 + `RTX 5080 Laptop 16 303 Mio GDDR7` (`sm_120`, CUDA 13.0), strictement hors Colab (`0 CU`).
>
> **Discipline épistémique** : chaque grandeur est étiquetée **[Vérifié]** (prouvé par script arithmétique exact, lu dans le code source, ou mesuré sur cet hôte dans [`01-infrastructure-et-baselines.md`](01-infrastructure-et-baselines.md) et [`architecture/analyse-comparative-et-decision.md`](../../architecture/analyse-comparative-et-decision.md)) ou **[Projeté]** (modèle analytique ancré sur les mesures réelles de l'hôte : `compute_ms = 962,8 ms` à `10B`, PCIe Gen 5 ×8 `28,65 Go/s` à `asyncEngineCount = 1` et recouvrement `85,5 %`, VRAM libre `14,69 Gio`, GDDR7 `790,5 Go/s`, DDR5 24T `89,4 Go/s`, NVMe `1,68 Go/s` `O_DIRECT+fsync`).

---

## 1. Dimensionnement binaire exact (`1B`, `10B`, `50B`, `100B`)

### 1.1 Table des 4 paliers cibles `"FIBC"` v1 **[Vérifié]**

Pour tout $n \ge 10^6$, la formule de Binet donne $\log_2 F(n) = n \log_2 \varphi - \frac{1}{2}\log_2 5 + \log_2(1 - (-1)^n \varphi^{-2n})$. Le terme correctif vérifie $|\log_2(1 - (-1)^n \varphi^{-2n})| < 10^{-2 \times 10^8}$ dès $n = 10^9$. Un calcul `Decimal` à 120 chiffres significatifs prouve que la partie fractionnaire de $n\log_2\varphi - \frac{1}{2}\log_2 5$ demeure éloignée de tout entier d'au moins $0{,}099$ sur tous les paliers cibles, garantissant l'exactitude absolue de $\mathrm{bitlen}(F(n)) = \lfloor n\log_2\varphi - \frac{1}{2}\log_2 5 \rfloor + 1$. La précision est contre-vérifiée bit pour bit sur les 5 valeurs certifiées du dépôt (`1M` à `10B` dans [`architecture/analyse-comparative-et-decision.md`](../../architecture/analyse-comparative-et-decision.md)).

Chaque trame `"FIBC"` v1 ([`FibCPU/internal/fibc/format.go`](../../FibCPU/internal/fibc/format.go)) comporte un en-tête fixe de `24` octets (`"FIBC"`, `version = 1`, `n`, `bitlen` en little-endian) suivi de $L = \lceil \mathrm{bitlen}/64 \rceil$ limbes `uint64` LSW-first (`24 + 8L` octets).

| Palier | $N$ | `bitlen` exact | Partie fract. Binet | Limbes `uint64` ($L$) | Trame `"FIBC"` v1 (octets) | Taille SI (Go) | Taille binaire (Gio) |
|---|---:|---:|---:|---:|---:|---:|---:|
| **`1B`** | `1 000 000 000` | `694 241 913` | `0,469653254295` | `10 847 530` | `86 780 264` | `0,0868 Go` | `0,0808 Gio` |
| **`10B`** | `10 000 000 000` | `6 942 419 136` | `0,145208969944` | `108 475 299` | `867 802 416` | `0,8678 Go` | `0,8082 Gio` |
| **`50B`** | `50 000 000 000` | `34 712 095 681` | `0,369901039496` | `542 376 496` | `4 339 011 992` | `4,3390 Go` | `4,0410 Gio` |
| **`100B`** | `100 000 000 000` | `69 424 191 362` | `0,900766126435` | `1 084 752 991` | `8 678 023 952` | `8,6780 Go` | `8,0820 Gio` |
| **Somme (4 trames)** | — | — | — | **`1 746 452 316`** | **`13 971 618 624`** | **`13,9716 Go`** | **`13,0121 Gio`** |

### 1.2 Jalons intermédiaires et parité des limbes $(F(k), F(k-1), L(k))$ **[Vérifié]**

| Jalon | $N$ | `bitlen` $F(N)$ | Limbes $F(N)$ | Limbes $F(N-1)$ | Limbes $L(N)$ | Trame `"FIBC"` v1 |
|---|---:|---:|---:|---:|---:|---:|
| `1M` *(témoin)* | `1 000 000` | `694 241` | `10 848` | `10 848` | `10 848` | `86 808 o` |
| `10M` *(témoin)* | `10 000 000` | `6 942 418` | `108 476` | `108 476` | `108 476` | `867 832 o` |
| `100M` *(témoin)* | `100 000 000` | `69 424 191` | `1 084 753` | `1 084 753` | `1 084 753` | `8 678 048 o` |
| `2B` | `2 000 000 000` | `1 388 483 827` | `21 695 060` | `21 695 060` | `21 695 060` | `0,1736 Go` (`0,1616 Gio`) |
| `5B` | `5 000 000 000` | `3 471 209 567` | `54 237 650` | `54 237 650` | `54 237 650` | `0,4339 Go` (`0,4041 Gio`) |
| `25B` | `25 000 000 000` | `17 356 047 840` | `271 188 248` | `271 188 248` | `271 188 248` | `2,1695 Go` (`2,0205 Gio`) |
| `50B` | `50 000 000 000` | `34 712 095 681` | `542 376 496` | `542 376 495` | `542 376 496` | `4,3390 Go` (`4,0410 Gio`) |

**Point critique pour la section 3** : $F(50\text{B})$ compte **`542 376 496` limbes `uint64`**, soit **`+5 505 584` limbes (`+1,025 %`) au-dessus de $2^{29} = 536\,870\,912$**. Conséquence immédiate : sa convolution carrée acyclique exige $2 L = 1\,084\,752\,992$ coefficients, ce qui dépasse $2^{30} = 1\,073\,741\,824$ de `1,025 %`, et sa demi-longueur $\lceil L/2 \rceil = 271\,188\,248$ dépasse $2^{28}$ de la même fraction.

---

## 2. DAG algébrique de jalons partagés (`Milestone DAG`)

### 2.1 Identités exactes de Doubling et Quintupling **[Vérifié sur $k \in \{0..500\}$]**

Notons $\varepsilon = (-1)^k \in \{+1, -1\}$. L'état canonique d'un jalon est la paire $(F(k), L(k))$, équivalente à $(F(k), F(k-1))$ par les bijections linéaires exactes (coût $O(L)$ en décalages/additions, zéro multiplication) :
$$F(k-1) = \frac{L(k) - F(k)}{2}, \qquad F(k+1) = \frac{L(k) + F(k)}{2}, \qquad L(k) = F(k) + 2 F(k-1)$$
avec l'invariant fondamental $L(k)^2 = 5 F(k)^2 + 4\varepsilon$.

#### Doubling $(F(k), L(k)) \to (F(2k), L(2k))$ en 2 carrés stricts

Plutôt que $F(2k) = F(k) L(k)$ et $L(2k) = L(k)^2 - 2\varepsilon$ (qui exige soit 5 transformées NTT, soit la rétention simultanée de $\widehat{F(k)}$ en mémoire fréquentielle), on exploite $F(k-1) = (L(k) - F(k))/2$ (forme Takahashi unifiée) :
$$S_a = F(k)^2, \qquad S_c = F(k-1)^2 = \left(\frac{L(k)-F(k)}{2}\right)^2$$
$$F(2k-1) = S_a + S_c, \qquad F(2k+1) = 4 S_a - S_c + 2\varepsilon$$
$$F(2k) = F(2k+1) - F(2k-1) = 3 S_a - 2 S_c + 2\varepsilon, \qquad L(2k) = F(2k+1) + F(2k-1) = 5 S_a + 2\varepsilon$$

- **Coût** : **2 carrés** (`4` transformées NTT de taille $\ge 2 L_k$), exécutables strictement *in-place* dans un seul tampon VRAM sans rétention fréquentielle, avec l'opérande le plus court possible ($F(k-1) < F(k) < L(k)$).
- **Preuve** : $F(2k-1)$ est produit directement sans coût additionnel.

#### Quintupling $(F(k), L(k)) \to (F(5k), L(5k))$ en 2 carrés + 2 produits finaux

Les identités exactes d'ordre 5 :
$$F(5k) = F(k)\bigl(25 F(k)^4 + 25\varepsilon F(k)^2 + 5\bigr), \qquad L(5k) = L(k)\bigl(L(k)^4 - 5\varepsilon L(k)^2 + 5\bigr)$$
se factorisent en substituant $L(k)^2 = 5S + 4\varepsilon$ (où $S = F(k)^2$, $Q = S^2 = F(k)^4$ et $\varepsilon^2 = 1$) :
$$L(k)^4 - 5\varepsilon L(k)^2 + 5 = (25 Q + 40\varepsilon S + 16) - (25\varepsilon S + 20) + 5 = 25 Q + 15\varepsilon S + 1$$
On calcule donc en **2 élévations au carré + 2 produits** :
1. $S = F(k)^2$ *(carré de taille $2 L_k$)* ;
2. $Q = S^2$ *(carré de taille $4 L_k$)* ;
3. $P_F = 25 Q + 25\varepsilon S + 5$ et $P_L = P_F - 10\varepsilon S - 4$ *(combinaisons linéaires $O(L_k)$)* ;
4. $F(5k) = F(k)\cdot P_F$ et $L(5k) = L(k)\cdot P_L$ *(deux produits déséquilibrés $1k \times 4k$)* ;
5. **Récupération de $F(5k-1)$ pour la preuve `< 2 Ko`** : $F(5k-1) = (L(5k) - F(5k)) \gg 1$ (exact car $L(n)$ et $F(n)$ ont toujours même parité).

#### Optimisation $P_{\text{hi}}$-partagé (*overlap-add* à 2 blocs) **[Vérifié sur $k \in \{1..500\}$]**

Un Quintupling naïf exécute deux produits pleins $1k \times 4k$ à la taille NTT $5k$ (`6` transformées de taille $5k = 30k$ éléments-transformées), ce qui rend `10B -> 50B` légèrement plus coûteux que `0 -> 50B` en Takahashi (`5,637G` vs `5,369G` éléments sous radix `{2,3,5}`). Or la différence $|P_F - P_L| = |10\varepsilon S + 4|$ est strictement inférieure à $B_M = 2^{64 M}$ pour $M = 2 L_k + 1$. En découpant $P_F = P_{\text{lo},F} + B_M P_{\text{hi}}$ ($0 \le P_{\text{lo},F} < B_M$), **la moitié haute $P_{\text{hi}}$ est strictement identique pour $P_F$ et $P_L$**, à une retenue/emprunt scalaire $b \in \{0, 1\}$ près :
- pour $k$ pair ($\varepsilon = +1$, cas de `1B`, `5B`, `10B`, `50B`, `100B`) : $P_{\text{lo},L} = (P_{\text{lo},F} - (10S + 4)) \bmod B_M$ avec emprunt $b \in \{0, 1\}$, d'où :
  $$F(5k) = F(k)\cdot P_{\text{lo},F} + B_M\bigl(F(k)\cdot P_{\text{hi}}\bigr), \qquad L(5k) = L(k)\cdot P_{\text{lo},L} + B_M\bigl(L(k)\cdot P_{\text{hi}} - b\cdot L(k)\bigr)$$
- pour $k$ impair ($\varepsilon = -1$) : $P_{\text{lo},L} = (P_{\text{lo},F} + (10S - 4)) \bmod B_M$ avec retenue $c \in \{0, 1\}$ et $+c\cdot L(k)$.

En réutilisant $\widehat{F(k)}$, $\widehat{L(k)}$ et $\widehat{P_{\text{hi}}}$ dans le domaine NTT de taille $\ge L_k + M \approx 3 L_k$, les deux produits finaux ne demandent que **`9` transformées de taille $3k$ (`27k`)** au lieu de `30k` :
- `1` fwd($F$), `1` fwd($L$), `1` fwd($P_{\text{hi}}$), `2` inv($F\cdot P_{\text{hi}}, L\cdot P_{\text{hi}}$), `1` fwd($P_{\text{lo},F}$), `1` inv($F\cdot P_{\text{lo},F}$), `1` fwd($P_{\text{lo},L}$), `1` inv($L\cdot P_{\text{lo},L}$).
- À `10B -> 50B`, $L_L + M = 108\,475\,300 + 216\,950\,599 = 325\,425\,899 < 5 \cdot 2^{26} = 335\,544\,320$ (**`2,50 Gio`/tampon VRAM** au lieu de `5,00 Gio`), réduisant `10B -> 50B` de **`-17,8 %`** vs Quintupling naïf et **`-13,7 %`** sous Takahashi depuis zéro (`4,631G` vs `5,369G` éléments).

Toutes ces identités (Doubling, Quintupling direct, Quintupling $P_{\text{hi}}$-partagé en bases $2^8$ et $2^{64}$, $F(n-1)$ et Cassini $F(n-1)^2 + F(n)F(n-1) - F(n)^2 = (-1)^n$) ont été **vérifiées sans exception pour tout $k \in \{0..500\}$**.

### 2.2 Topologie du `Milestone DAG` et économie exacte sur `-list 1B,10B,50B,100B`

```mermaid
flowchart LR
    S0["0 → 1B\nTakahashi\n(0,101G élém.)"] --> N1B["Jalon 1B\n(F, L) · 86,8 Mo\nFIBC + Preuve <2 Ko"]
    N1B -->|"Quintupling ×5\n(P_hi partagé)"| N5B["Relais 5B\n(F, L) · 433,9 Mo"]
    N5B -->|"Doubling ×2\n(2 carrés)"| N10B["Jalon 10B\n(F, L) · 867,8 Mo\nFIBC + Preuve <2 Ko"]
    N10B -->|"Quintupling ×5\n(P_hi partagé, N=5·2^26)"| N50B["Jalon 50B\n(F, L) · 4,34 Go\nFIBC + Preuve <2 Ko"]
    N50B -->|"Doubling ×2\n(2 carrés → 100B)"| N100B["Jalon 100B\n(F, F-1) · 8,68 Go\nFIBC + Preuve <2 Ko"]
```

**Bilan exact par script** (somme des éléments-transformées $\sum N$ et papillons $\sum N \log_2 N$ par premier NTT sur limbes base $2^{64}$, à multiplier par `3` pour CRT 3 premiers) **[Vérifié]** :

| Stratégie sur `-list 1B,10B,50B,100B` | Radix `{2,3,5}` : $\sum N$ (gain) | Radix `{2,3,5}` : $\sum N\log_2 N$ (gain) | Radix `{2,3}` : $\sum N$ (gain) | Puiss. de 2 `{2}` : $\sum N$ (gain) |
|---|---:|---:|---:|---:|
| **4 Takahashi indépendants (baseline)** | `17,281G` (`0,00 %`) | `497,08G` (`0,00 %`) | `20,502G` (`0,00 %`) | `26,978G` (`0,00 %`) |
| **Préfixes binaires seuls (`50B -> 100B`)** | `11,912G` (`-31,07 %`) | `345,03G` (`-30,59 %`) | `14,059G` (`-31,42 %`) | `18,388G` (`-31,84 %`) |
| **DAG `1B→5B→10B→50B→100B` (Quintupling direct)** | `12,197G` (`-29,42 %`) | `358,08G` (`-27,96 %`) | `14,076G` (`-31,34 %`) | `17,918G` (`-33,58 %`) |
| **DAG `1B→5B→10B→50B→100B` ($P_{\text{hi}}$-partagé)** | **`11,090G` (`-35,83 %`)** | **`322,62G` (`-35,10 %`)** | **`12,767G` (`-37,73 %`)** | **`16,207G` (`-39,93 %`)** |
| **DAG `1B→2B→10B→50B→100B` ($P_{\text{hi}}$-partagé)** | `11,107G` (`-35,73 %`) | `322,87G` (`-35,05 %`) | `12,784G` (`-37,64 %`) | `16,307G` (`-39,55 %`) |
| **DAG branché `1B→5B→{10B, 25B→50B→100B}` ($P_{\text{hi}}$)** | `11,459G` (`-33,69 %`) | `333,17G` (`-32,98 %`) | `13,371G` (`-34,78 %`) | `17,281G` (`-35,95 %`) |

*Note de reproductibilité* : la colonne `Radix {2,3,5}` évalue les longueurs admissibles à **au plus un facteur impair** $\{2^a,\, 3\cdot 2^a,\, 5\cdot 2^a\}$ (noyau 4-step à tête de ligne $r_0 \in \{1, 3, 5\}$, sans composite $15\cdot 2^a$ ; autoriser $15\cdot 2^a$ abaisserait les totaux à `17,213G` / `10,956G` / `4,530G`, soit `-36,35 %`).

**Enseignements clés** :
1. Sur `{1B, 10B, 50B, 100B}`, le partage binaire seul capture `50B -> 100B` (`-31,1 %`) mais recalcule intégralement `1B`, `10B` et `50B` car les facteurs `5` détruisent les préfixes binaires.
2. Le Quintupling naïf (`-29,4 %` en radix `{2,3,5}`) n'améliore pas le partage binaire seul ; c'est la **factorisation $P_{\text{hi}}$-partagée** qui fait basculer le `Milestone DAG` linéaire en tête sur tous les jeux de radices (**`-35,83 %` à `-39,93 %`**), tout en divisant par deux le tampon VRAM du pas `10B -> 50B` (`2,50 Gio`).
3. **Intégration de la preuve *commit-then-challenge* (`< 2 Ko`)** : à chaque jalon émis ($n \in \{1\text{B}, 10\text{B}, 50\text{B}, 100\text{B}\}$), l'état $(F(n), L(n))$ livre immédiatement $F(n-1) = (L(n) - F(n))/2$. Le worker émet `COMMIT` (`sha256` `"FIBC"` v1, `sci` $O(1)$), reçoit les 8 premiers `CHALLENGE` dans $[2^{62}, 2^{63})$ hors `ForbiddenPrimes`, et renvoie `PROOF` avec les 16 résidus `(fn_mod_p, fnm1_mod_p)`, `cassini_ok` et l'auto-vérification du dernier pas (`doubling_ok` ou `quintupling_ok` mod $p_{\text{int}} = 2^{61}-1$).

### 2.3 Généralisation à une liste arbitraire $n_1, \dots, n_m$

Pour une requête `-list n_1, ..., n_m` quelconque, l'ordonnanceur construit le plan en cinq étapes déterministes :
1. **Déduplication et tri** : tri croissant $n_{(1)} < \dots < n_{(r)}$ avec table de permutation pour restituer les trames `"FIBC"` v1 dans l'ordre demandé (ou streaming direct si trié).
2. **Trie de préfixes binaires** : chaque entier $n_{(i)}$ est décomposé en chaîne de préfixes $\lfloor n_{(i)} / 2^d \rfloor$. Tout nœud interne commun (ex. `50B` pour `100B`, ou `3125M` pour `25B` et `50B`) n'est calculé qu'une fois ; le coût d'une arête binaire $k \to 2k+\delta$ est $C_{\text{dbl}}(k) = 2\cdot\mathrm{Sqr}(k)$.
3. **Raccourcis multiplicatifs et additifs** : pour chaque cible $n_{(j)}$, on évalue l'ajout d'une arête depuis tout nœud déjà présent $k$ si :
   - **Écart additif court** : $0 < n_{(j)} - k \le \Delta_{\max} \approx 64$ (avance additive roulante en $O(\Delta \cdot L_k)$, comme dans [`FibCPU/internal/fibonacci/list.go`](../../FibCPU/internal/fibonacci/list.go)) ;
   - **Tripling ($n_{(j)} = 3k$)** : $F(3k) = F(k)(5S + 3\varepsilon)$ et $L(3k) = L(k)(5S + 3\varepsilon) - 2\varepsilon L(k)$ (vérifié sur $k=0..500$) : $\widehat{P_F}$ est 100 % partagé (`19k` vs `24k` en Takahashi, **`-20,8 %`**) ;
   - **Quintupling $P_{\text{hi}}$-partagé ($n_{(j)} = 5k$)** : retenu dès que $C_{\text{quint},P_{\text{hi}}}(k) < C_{\text{tak}}(5k \setminus \text{préfixe})$ (**`-13,7 %`** en radix `{2,3,5}`).
   Un parcours de plus court chemin sur le DAG (ou programmation dynamique par nœud) sélectionne l'arborescence couvrante de coût minimal en papillons pondérés.
4. **Ordonnancement hétérogène CPU / GPU** :
   - Les sous-arbres indépendants de taille $n \le N_{\text{gpu-min}} \approx 2 \times 10^8$ (`200M`) sont routés vers le pool CPU 24 cœurs (évitant la latence de lancement CUDA/PCIe) ;
   - Les branches indépendantes secondaires dont le temps CPU projeté est inférieur au chemin critique GPU (ex. `5B -> 10B` dans le DAG branché pendant que le GPU calcule `5B -> 25B -> 50B`) sont volées par le CPU (`work-stealing`), alors que la colonne vertébrale lourde (`>= 500M..100B`) reste sur le GPU en pipeline 3 étages.
5. **Gestion de la RAM par durée de vie (*liveness*)** : chaque nœud porte un compteur de références égal à son degré sortant plus `1` si sa trame `"FIBC"` v1 doit être exportée. Dès que le compteur tombe à `0` (après `PROOF` validé et vidage NVMe), ses tampons RAM sont recyclés. Sur le DAG linéaire `1B→5B→10B→50B→100B`, un seul jalon vit en RAM à la fois (`<= 8,08 Gio` à `50B`), maintenant le pic RAM égal à celui d'un calcul `100B` isolé.

---

## 3. Architectures de multiplication géante à `50B` et `100B` en local (`0 CU`)

### 3.1 Plafonds vérifiés de l'existant dans le monorepo **[Vérifié dans le code source]**

L'inspection directe de [`FibCPU/internal/bigfft/fft.go`](../../FibCPU/internal/bigfft/fft.go), [`pool.go`](../../FibCPU/internal/bigfft/pool.go), [`FibCPU/internal/fibonacci/memory/budget.go`](../../FibCPU/internal/fibonacci/memory/budget.go), [`FibGPU/engines/cuda/include/primes_ntt.cuh`](../../FibGPU/engines/cuda/include/primes_ntt.cuh), [`carry_cub.cuh`](../../FibGPU/engines/cuda/include/carry_cub.cuh), [`crt_carry.cu`](../../FibGPU/engines/cuda/src/crt_carry.cu) et [`FibGPU/engines/cpu-flint/src/fib_flint.c`](../../FibGPU/engines/cpu-flint/src/fib_flint.c) donne les exigences exactes suivantes :

| Palier | $S = 8L$ (`F(N)`) | `FibGPU cuda-ntt` (2×48b, 2 tampons + `1,5S`) | `FibGPU cpu-flint` (`10,5S` T8 / `9,19S` T7) | `FibCPU` (`EstimateMemoryUsage` / `PolValues` seul) | Verdict sur cet hôte (`63,4 Gio` RAM, `15,92 Gio` VRAM) |
|---|---:|---:|---:|---:|---|
| **`1B`** | `0,081 Gio` | $N = 2^{24}$ · `0,373 Gio` VRAM | `0,849 / 0,743 Gio` RAM | `2,715 Gio` / `0,188 Gio` (`k=15`) | **OK** (`cuda-ntt` `477 ms` wall) |
| **`10B`** | `0,808 Gio` | $N = 3\cdot 2^{26}$ · `4,226 Gio` VRAM | `8,486 / 7,425 Gio` RAM | `15,807 Gio` / `1,626 Gio` (`k=16`) | **OK** (`cuda-ntt` `963 ms` compute) |
| **`20B`** | `1,616 Gio` | $N = 3\cdot 2^{27}$ · `8,452 Gio` VRAM | `16,972 / 14,851 Gio` RAM | `30,355 Gio` / `3,251 Gio` (`k=16`) | **OK** (`cuda-ntt` sous `14,69 Gio` libres) |
| **`50B`** | `4,041 Gio` | $N = 3\cdot 2^{28}$ · **`18,115 Gio` VRAM** | `42,431 / 37,127 Gio` RAM | **`73,998 Gio`** / `8,126 Gio` (`k=16`) | `cuda-ntt` **bloqué** (plafond mesuré `max_supported_n = 37 119 342 902`, `18,115 > 14,69 Gio` libres, `exit 4`) ; `cpu-flint` OK seulement si `.wslconfig >= 48GB` ; `FibCPU` **bloqué** (`largeWordPools` capé à `4 Gio` + `> 63,4 Gio`) |
| **`100B`** | `8,082 Gio` | $N = 3\cdot 2^{29}$ · **`36,229 Gio` VRAM** | **`84,861 / 74,254 Gio` RAM** | **`146,736 Gio`** / `16,251 Gio` (`k=16`) | **TOUS BLOQUÉS** en local (`cuda-ntt` `2,47×` VRAM libre ; `cpu-flint` `> 63,4 Gio` RAM ; `FibCPU` `> 2,3×` RAM) |

**Diagnostic racine** : `FibGPU cuda-ntt` souffre de trois multiplicateurs cumulatifs en VRAM : (1) le découpage en mots de 48 bits ajoute `+33,3 %` d'éléments NTT (`723,2M` vs `542,4M` à `50B`), (2) les 2 premiers $p_1, p_2$ résident simultanément (`16 N` octets), et (3) le pool d'opérandes `1,5 S` immobilise `12,12 Gio` en VRAM. Côté CPU, `cpu-flint` exige `~9,2–10,5× S` pour le parallélisme multi-thread FLINT, et `FibCPU` souffre du plafond `largeWordMaxWords = 512M` (`4 Gio`) ainsi que de la surallocation Schönhage-Strassen dans les anneaux de Fermat (`2×` à `2,5×` par `PolValues`).

---

### 3.2 Option A (`FibCPU++` Go pur) : hors-cœur / NTT 4-step en Go 0-dep

- **Principe** : remplacer l'anneau de Fermat en RAM de `internal/bigfft` (qui exige `~16,25 Gio` par `PolValues` à `100B`, soit `> 48 Gio` pour `xp`, `yp`, `rp`, arène et scratch) par une **NTT 4-step séquentielle à 3 premiers 64 bits** en Go pur (sans dépendance tierce), avec tampons alloués hors-tas (`mmap` anonyme ou fichier NVMe temporaire pour les résidus $R_1, R_2$ si la RAM libre est `< 32 Gio`) et `GOMEMLIMIT` strict pour contenir le GC.
- **Évaluation sur l'hôte** :
  - **RAM / NVMe** : en tout-RAM (`63,4 Gio` natif Windows), pic **`~29–32 Gio`** (compatible sans swap) ; en mode hors-cœur `mmap` NVMe (nécessaire sous WSL2 par défaut `31 Gio`), `16–24 Gio` de trafic disque par carré (`~100–150 Go` écrits pour `100B`).
  - **Temps projeté [Projeté]** (ancré sur `FibCPU win-fast = 8,80 s` à `10B`, facteur d'échelle $n\log n$ exact de $5\cdot\frac{\log(5\cdot 10^{10})}{\log(10^{10})} = \mathbf{5,35\times}$ à `50B` et $10\cdot\frac{\log(10^{11})}{\log(10^{10})} = \mathbf{11,00\times}$ à `100B`) : **`~47–75 s` à `50B`**, **`~97–155 s` à `100B`** (la borne basse suppose tout-RAM + assembleur Go `mulq`, la borne haute inclut le débordement NVMe et l'absence de BMI2/AVX2 intrinsèques dans le compilateur Go).
  - **Verdict** : viable comme repli portable `100 %` Go sans GPU, mais **`~8×` à `12×` plus lent** que l'Option C hybride.

### 3.3 Option B (CPU natif pur : Rust / C17-FLINT / Mojo AVX2) en RAM DDR5 (`64 Gio`)

- **Principe** : exécuter la **NTT 4-step séquentielle à 3 premiers 64 bits sur limbes base $2^{64}$** directement en DDR5 hôte sur les 24 cœurs (`8P + 16E`, BMI2 `mulx` + ADX `adcx`/`adox` + AVX2 ; noter que le Core Ultra 9 275HX / Arrow Lake-HX **ne dispose pas d'AVX-512**), avec un seul tampon NTT actif de `8 N` octets (`10,00 Gio` à `100B`), suivi de Garner CRT 192 bits en flux.
- **Comparaison des variantes natives CPU** :
  - **C17 / FLINT 3.6.0** : franchit `50B` si `.wslconfig` relève WSL2 à `memory=52GB` (`~37–42 Gio` RAM, **`~35,8 s` [Projeté]** = `6,70 s × 5,35`), mais **échoue à `100B`** (`74,3–84,9 Gio` > `63,4 Gio` hôte) sans découpage Karatsuba manuel autour de `flint_mpn_sqr` (qui ramènerait le pic RAM à `~46–52 Gio` au prix de `+50 %` de calcul, soit `~110 s` [Projeté]).
  - **Rust 1.99.1 (`rayon` + `mulx`/`adcx` + work-stealing P/E-cores)** ou **C17/C++20 natif** : pic RAM maîtrisé à **`~28,8–31 Gio`** à `100B` (compatible `63,4 Gio` Windows natif ou WSL2 `memory=52GB`), zéro GC, contrôle exact du tuilage L1/L2 dans les passes colonnes/lignes.
  - **Mojo 1.1.0 (WSL)** : SIMD expressif (`def` + `raises` en 1.x), mais limité au runtime WSL2, sans accès direct optimal à `mulx`/`adcx` 64×64→128 hors inline MLIR/LLVM et sans maturité opérationnelle sur ce monorepo (zéro bénéfice mesuré sur Rust/C17 pour de l'arithmétique entière 64 bits scalaire/BMI2).
- **Temps projeté [Projeté]** (ancré sur `cpu-flint = 6,70 s` à `10B`, ratio `~1,1×` pour 3×64b vs `fft_small` AVX2 de FLINT, facteurs `5,35×` / `11,00×`) : **`~40,1 s` à `50B`**, **`~82,5 s` à `100B`**.
- **Verdict** : excellent moteur CPU autonome (et bloc de construction idéal pour la partie hôte de l'Option C), mais `~6×` à `8×` plus lent que la RTX 5080.

---

### 3.4 Option C (Recommandée) : Hybride CPU `64 Gio` + GPU RTX 5080 `16 Gio` (CRT séquentiel 3×64 bits base $2^{64}$)

#### 3.4.1 Les 3 nombres premiers NTT 64 bits explicites **[Vérifié par script]**

L'ancien second premier de `FibGPU` ($P_2^{\text{old}} = 2^{64} - 2^{34} + 1$) vérifie $(P_2^{\text{old}} - 1) \bmod 5 = 2$ et **ne supporte pas le radix-5** ($N = 5 \cdot 2^{28}$). Nous exhibons et vérifions par script (primalité déterministe Miller–Rabin 7 bases exacte $< 2^{64}$, factorisation complète de $p_j - 1$, plus petite racine primitive $g_j$, ordres exacts, et repliement modulaire 3-passes sur $(p_j-1)^2$) un triplet de premiers $> 2^{63}$ supportant **simultanément les radices 2, 3 et 5** jusqu'à $15 \cdot 2^{32}$ :

| Premier | Forme algébrique | Valeur décimale & hexadécimale | $\varepsilon_j = 2^{64} - p_j$ | Factorisation exacte de $p_j - 1$ | $(v_2, v_3, v_5)$ | $g_j$ |
|---|---|---|---|---|---:|---:|
| **$p_1$** *(Goldilocks, ex-`P1`)* | $2^{64} - 2^{32} + 1$ | `18 446 744 069 414 584 321` (`0xffffffff00000001`) | `0x00ffffffff` | $2^{32}\cdot 3\cdot 5\cdot 17\cdot 257\cdot 65537$ | `(32, 1, 1)` | `7` |
| **$p_2$** *(Solinas pur)* | $2^{64} - 2^{40} + 1$ | `18 446 742 974 197 923 841` (`0xffffff0000000001`) | `0xffffffffff` | $2^{40}\cdot 3^2\cdot 5\cdot 7\cdot 13\cdot 17\cdot 241$ | `(40, 2, 1)` | `19` |
| **$p_3$** *(pseudo-Solinas)* | $2^{64} - 241\cdot 2^{32} + 1$ | `18 446 743 038 622 433 281` (`0xffffff0f00000001`) | `0xf0ffffffff` | $2^{32}\cdot 3\cdot 5\cdot 233\cdot 1\,228\,889$ | `(32, 1, 1)` | `7` |

**Racines primitives de l'unité vérifiées** :

| Premier | $\omega_{2^{32}} = g_j^{(p_j-1)/2^{32}}$ | $\omega_3 = g_j^{(p_j-1)/3}$ | $\omega_5 = g_j^{(p_j-1)/5}$ | $\omega_{5\cdot 2^{28}} = g_j^{(p_j-1)/(5\cdot 2^{28})}$ |
|---|---|---|---|---|
| **$p_1$** | `0x185629dcda58878c` | `0xfffffffe00000001` | `0x130e07948a9d41d6` | `0x4718f81fd3970aa1` |
| **$p_2$** | `0x07a8975c3b1b6595` | `0xe9f97829c8234cd0` | `0xca06910680608d89` | `0x17a66d3caf283805` |
| **$p_3$** | `0x502de782ad5ddbd1` | `0xbf925db960c58ba8` | `0xbae5c8f965545115` | `0x5dfa3c139cdb30c5` |

**Propriétés arithmétiques et sécurité vérifiées** :
- **Réduction rapide PTX / x86-64** : $p_1$ utilise la réduction Goldilocks directe ($2^{64} \equiv 2^{32}-1$, $2^{96} \equiv -1$). Pour $p_2$ et $p_3$, comme $\varepsilon_j < 2^{40}$, le repliement en 3 passes procède ainsi : $z_0 = a\cdot b < 2^{128}$ $\to$ passe 1 : $z_1 = \mathrm{lo}_0 + \mathrm{hi}_0\cdot\varepsilon_j < 2^{104} + 2^{64}$ ($\mathrm{hi}_1 \le 2^{40}$) $\to$ passe 2 : $z_2 = \mathrm{lo}_1 + \mathrm{hi}_1\cdot\varepsilon_j < 2^{80} + 2^{64}$ ($\mathrm{hi}_2 \le 2^{16}$) $\to$ passe 3 : le terme replié vérifie $\mathrm{hi}_2\cdot\varepsilon_j < 2^{56}$, d'où $z_3 = \mathrm{lo}_2 + \mathrm{hi}_2\cdot\varepsilon_j < 2^{64} + 2^{56}$ ($\mathrm{lo}_3$ sur 64 bits + retenue finale $\mathrm{hi}_3 \in \{0, 1\}$), puis $\mathrm{lo}_3 + \mathrm{hi}_3\cdot\varepsilon_j < 2^{64}$ (sans débordement `uint64`, suivi d'au plus une soustraction conditionnelle `- p_j`). Cette structure est identique à `ct_mulmod_p2_3pass` de `primes_ntt.cuh` (et pour $p_2$, `hi * (2^40 - 1) = (hi << 40) - hi` n'exige même aucune multiplication).
- **Zéro dépaquetage 64→48 bits** : chaque limbe `uint64` est chargé directement en réduisant `x >= p_j ? x - p_j : x` (une instruction `selp`/`cmov`, et un limbe aléatoire est déjà $< p_j$ avec probabilité $1 - 2^{-24} = 99{,}999994\,\%$).
- **Disjonction absolue avec l'oracle `CHALLENGE`** : $p_1, p_2, p_3 > 2^{63}$, donc strictement hors de l'espace de tirage $[2^{62}, 2^{63})$ défini dans [`FibGPU/internal/oracle/primes.go`](../../FibGPU/internal/oracle/primes.go) (tout en devant être ajoutés à `ForbiddenPrimes` par défense en profondeur).
- **Constantes CRT de Garner 192 bits** (vérifiées sur 10 010 vecteurs dont $M-1$ et $5\cdot 2^{28}(2^{64}-1)^2$) :
  - $p_1^{-1} \bmod p_2 = \texttt{0xfffffefffefeff01}$ (`18 446 742 974 181 080 833`)
  - $p_1^{-1} \bmod p_3 = \texttt{0x0ffffff0eeeeeef0}$ (`1 152 921 439 896 006 384`)
  - $p_2^{-1} \bmod p_3 = \texttt{0x0000000011111101}$ (`286 331 137`, seulement 29 bits car $p_3 - p_2 = 15\cdot 2^{32}$)
  - $(p_1 p_2)^{-1} \bmod p_3 = \texttt{0x0fedcb9a99abcde0}$ (`1 147 797 344 912 920 032`)

#### 3.4.2 Preuve de non-débordement CRT sur limbes base $2^{64}$ **[Vérifié par script]**

Le module combiné vaut :
$$M = p_1 p_2 p_3 = 6\,277\,101\,007\,558\,886\,537\,248\,224\,205\,489\,330\,094\,494\,337\,473\,908\,351\,959\,041 \approx 2^{191{,}99999983}$$
Dans une convolution linéaire acyclique de deux entiers de $L \le N/2$ limbes base $2^{64}$, chaque coefficient vérifie $c_i \le L\,(2^{64}-1)^2 < N\,(2^{64}-1)^2$. Même sous la borne stricte $N\,(2^{64}-1)^2$ :

| Longueur NTT $N$ | Usage cible | Borne $N\cdot (2^{64}-1)^2$ | Marge sous $M$ (borne $N$) | Marge réelle (borne $L \le N/2$) |
|---|---|---:|---:|---:|
| $2^{29} = 536\,870\,912$ | `10B→50B` ($Q=S^2$), Karatsuba+queue | $< 2^{157{,}00}$ | `35,00 bits` | `36,00 bits` |
| $5\cdot 2^{27} = 671\,088\,640$ | **`50B` direct / `100B` Karatsuba C(ii-b)** | $< 2^{157{,}32}$ | `34,68 bits` | `35,68 bits` |
| $3\cdot 2^{28} = 805\,306\,368$ | **`100B` Karatsuba C(ii-a)** (sans radix-5) | $< 2^{157{,}58}$ | `34,42 bits` | `35,42 bits` |
| $2^{30} = 1\,073\,741\,824$ | Référence $2^{30}$ | $< 2^{158{,}00}$ | `34,00 bits` | `35,00 bits` |
| $5\cdot 2^{28} = 1\,342\,177\,280$ | **`100B` direct in-VRAM C(i) & Bailey** | $< 2^{158{,}32}$ | `33,68 bits` | `34,68 bits` |
| $3\cdot 2^{30} = 3\,221\,225\,472$ | **`250B` Bailey hors-VRAM C(iii) / `A100` in-VRAM** *(rectifié `[VÉRIFIÉ]` : $2 L(125\text{B}) = 2\,711\,882\,476 > 5\cdot 2^{29}$ de $+1{,}025\,\%$)* | $< 2^{159{,}58}$ | `32,42 bits` | `33,42 bits` |
| $3\cdot 2^{31} = 6\,442\,450\,944$ | **`500B` `A100/H100 80G` in-VRAM C(i)** (`[VÉRIFIÉ]`) | $< 2^{160{,}58}$ | `31,42 bits` | `32,42 bits` |
| $2^{32} = 4\,294\,967\,296$ | **`395B` limite 2-adique $p_1, p_3$** | $< 2^{160{,}00}$ | `32,00 bits` | `33,00 bits` |

Aucun débordement CRT n'est possible jusqu'à la limite algébrique $N = 15\cdot 2^{32}$ (**`28,09` bits** de marge résiduelle sous la borne stricte $N\cdot(2^{64}-1)^2$, et **`29,09` bits** sous la borne acyclique réelle $L \le N/2$).

#### 3.4.3 Comparaison des 3 variantes GPU sur le pas final `50B → 100B`

**Ancrages empiriques mesurés sur cet hôte [Vérifié]** :
- **Calcul GPU** : à `10B`, `FibGPU cuda-ntt` (2 premiers, 48 bits) traite exactement `3,221G` éléments-transformées (`85,64G` papillons $N\log_2 N$) en `962,8 ms` compute pur sur RTX 5080, soit **`88,94 G-papillons/s`** (`3,35 G-élém./s`), incluant CRT/Carry et dépaquetage. En Option C (CRT/Carry déporté sur CPU, zéro dépaquetage 48 bits, compensant le repliement 3-passes de $p_2, p_3$), `88,94 G-papillons/s` constitue un ancrage conservateur solide.
- **Bus PCIe et VRAM mesurés (`01-infrastructure-et-baselines.md`)** : VRAM libre **`14,69 Gio`** (garde stricte $\min(92\,\% \cdot 14{,}69,\; 14{,}69 - 1) = \mathbf{13{,}51\text{ Gio}}$), lien actif PCIe Gen 5 ×8 à **`28,66 Go/s` H2D** et **`28,63 Go/s` D2H**, **`asyncEngineCount = 1`** (un seul moteur DMA : H2D et D2H se **partagent** `28,72 Go/s` agrégés au lieu de fonctionner en full-duplex), et recouvrement mesuré DMA+calcul de **`85,5 %`** (soit $14{,}5\,\%$ de pénalité résiduelle). La colonne `@12 Go/s` est conservée à titre d'analyse de sensibilité pour un lien PCIe dégradé.

Sous `asyncEngineCount = 1`, le temps DMA vaut $T_{\text{PCIe}} = (V_{\text{H2D}} + V_{\text{D2H}}) / 28{,}65$, et le temps mur d'une variante double-tamponnée vaut $\max(T_{\text{GPU}}, T_{\text{PCIe}}) + 0{,}145\min(T_{\text{GPU}}, T_{\text{PCIe}}) + T_{\text{fill/drain}}$.

| Variante au pas final `50B → 100B` (`a²` + `c²`, 3 premiers) | Tampon NTT VRAM | VRAM totale (vs garde `13,51 Gio`) | Travail NTT (élém.) | $T_{\text{GPU}}$ **[Projeté]** | H2D + D2H (Go) | $T_{\text{PCIe}}$ @`28,65 Go/s` | Temps mur hôte **[Projeté]** | Sensib. @`12 Go/s` **[Projeté]** |
|---|---:|---|---:|---:|---:|---:|---:|---:|
| **C(i) Direct $N = 5\cdot 2^{28}$** *(1 tampon, `d_in` hôte)* | `10,00 Gio` | **`10,60 Gio` (OK, +2,91 Gio)** `[VÉRIFIÉ]` | **`16,11G`** | **`5,49 s`** | `78,1` (`26,0+52,1`) | `2,73 s` | **`8,22 s`** | `12,00 s` |
| **C(i)+ Direct $N = 5\cdot 2^{28}$** *(1 tampon, `d_in` GPU)* | `10,00 Gio` | `14,64 Gio` **(Rejeté `> 13,51`)** `[VÉRIFIÉ]` | `16,11G` | `5,49 s` | `60,8` (`8,7+52,1`) | `2,12 s` | *`7,61 s` (hors garde)* | *`10,56 s`* |
| **C(ii-b) Karatsuba + $N = 5\cdot 2^{27}$** *(2 tampons + `d_in` demi-opérande, 0 queue)* | `5,00 Gio` | **`12,62 Gio` (OK, +0,89 Gio)** `[VÉRIFIÉ]` | `24,16G` | `7,96 s` | `91,1` (`13,0+78,1`) | `3,18 s` | **`8,65 s`** | **`9,60 s`** |
| **C(ii-a) Karatsuba + $N = 3\cdot 2^{28}$** *(1 tampon, sans rad-5)* | `6,00 Gio` | **`8,2 Gio` (OK, +5,3 Gio)** | `28,99G` | `9,64 s` | `91,1` (`13,0+78,1`) | `3,18 s` | `12,82 s` | `17,23 s` |
| **C(ii-c) Karatsuba + $N = 2^{29}$ + queue $X_2$ (`1,025 %`)** | `4,00 Gio` | `10,2 Gio` (OK, 2 tampons) | `26,98G` | `8,54 s` | `92,0` (`13,1+78,9`) | `3,21 s` | `9,23 s` | `10,19 s` |
| **C(iii) Bailey 4-step hors-VRAM** *(tuilé, `250B+`)* | `1,0–2,0 Gio` | **`<= 2,2 Gio` (OK, +11,3 Gio)** | `16,11G` | `5,49 s` | `335,8` (`154,9+180,9`) | `11,72 s` | `13,35 s` | `29,66 s` |

**Arbitrage technique précis sur les mesures réelles de cet hôte** *(empreintes VRAM recalculées `[VÉRIFIÉ]` sous overhead CUDA uniforme `0,60 Gio` : `C(i) = 10,00 + 0,60 = 10,60 Gio`, `C(i)+ = 10,00 + 4,041 + 0,60 = 14,64 Gio`, `C(ii-b) = 2×5,00 + 2,0205 d_in + 0,60 = 12,62 Gio`)* :
1. **`C(i)` Direct $N = 5\cdot 2^{28}$ (`10,60 Gio` VRAM, `d_in` hôte) l'emporte sur cet hôte en pré-PoC-3 (`8,22 s`)** : grâce au lien PCIe Gen 5 ×8 mesuré à **`28,65 Go/s`**, les `78,1 Go` de transferts sérialisés ne coûtent que **`2,73 s`**. `C(i)` est à la fois **plus rapide** (`8,22 s` vs `8,65 s` pour `C(ii-b)`), **moins gourmand en VRAM** (`10,60 Gio` vs `12,62 Gio`, `+2,91 Gio` sous la garde `13,51 Gio` sur les `14,69 Gio` libres) et **sans découpage Karatsuba**. À l'inverse, `C(i)+` (`14,64 Gio` avec `d_in` résident) dépasse la garde `13,51 Gio` et est écarté en local *(note : PoC-3 dans le Dossier 05 recalibre `sm_120` à `160,9 G-papillons/s`, inversant le vainqueur en faveur de `C(ii-b)` `5,09 s` vs `C(i)` `5,78 s`)*.
2. **`C(ii-b)` Karatsuba + $N = 5\cdot 2^{27}$ (`12,62 Gio` double-tamponné + `d_in` demi-opérande, `8,65 s`) reste un second choix robuste** : à `+5 %` de `C(i)` sur PCIe Gen 5 ×8 avant PoC-3, il devient **vainqueur dès que le PCIe tombe sous `~23,6 Go/s`** (ex. **`-20 %`** à `12 Go/s`, `9,60 s` vs `12,00 s`) grâce au recouvrement `85,5 %` entre calcul et DMA.
3. **Constat honnête sur `C(ii-c)` ($N = 2^{29}$ + queue $X_2$)** : $F(50\text{B})$ dépassant $2^{29}$ de `5 505 584` limbes (`42,0 Mio`), le découpage $X = X_0 + B X_1 + B^2 X_2$ (vérifié par script sur 200 essais aléatoires avec extraction de retenue $X_0 + X_1 = Y + c B$, $c \in \{0, 1\}$) impose un terme croisé $2 X_2 (X_0 + B X_1)$ qui doit balayer tous les `536,87M` limbes de $X_0 + B X_1$. Même au découpage optimal (`9` blocs en $N = 2^{26}$), cette queue ajoute `7,65G` élém. (`2,24 s` GPU), portant `C(ii-c)` à `8,54 s` de calcul pur (`9,23 s` mur) — **dominé par `C(i)` (`8,22 s`) et `C(ii-b)` (`8,65 s`)** dès que le noyau radix-5 existe (déjà requis pour `10B → 50B` en $5\cdot 2^{26}$). *(Alternative sans radix-5 : Toom-3 sur $N = 3\cdot 2^{27}$, `3,00 Gio`/tampon, `7,76 s` calcul pur, mais interpolation signée et division exacte par 3 plus délicates.)*
4. **Rôle de `C(iii)` (Bailey 4-step tuilé hors-VRAM)** : en fusionnant la passe 2 (NTT lignes avant + mise au carré point à point $\cdot N^{-1}$ + NTT lignes inverse + twiddles inverses) en un seul aller-retour PCIe, Bailey ramène le trafic à `335,8 Go`, donnant sur cet hôte (`asyncEngineCount = 1`, `28,65 Go/s`) : `11,72 s` (PCIe) + `0,80 s` (non-recouvrement $0{,}145\times 5{,}49\text{ s}$) + `0,03 s` (amorçage/vidage tuile `1,0 Go`) + `0,80 s` (résidu de transposition DDR5 à `89,4 Go/s`) = **`13,35 s`** (et à `12 Go/s` : `27,98 + 0,80 + 0,08 + 0,80 =` **`29,66 s`**). Il n'occupe que **`<= 2,20 Gio` de VRAM**, et ouvre l'extension sans mur VRAM vers **`250B` ($N = 3\cdot 2^{30}$, `24,00 Gio`/tampon car $2 L(125\text{B}) = 2\,711\,882\,476 > 5\cdot 2^{29}$, `71,23 Gio` RAM hôte ou `~51 Gio` spill NVMe `[VÉRIFIÉ]`)** et au-delà.

#### 3.4.4 Décompte exact des pics VRAM et RAM hôte (`50B` et `100B`) **[Vérifié]**

L'optimisation clé sur la RAM hôte repose sur trois propriétés prouvées :
1. **Troncature acyclique à `2L` limbes** : après NTT inverse mod $p_j$, les $N - 2L$ éléments de queue (`1,918 Gio` dans $5\cdot 2^{28}$) sont mathématiquement nuls (vérifiés par un noyau sentinelle GPU de coût négligeable, **jamais transférés sur PCIe ni stockés en RAM**). Chaque tampon résidu $R_j$ pèse exactement **`8,082 Gio`** (et `4,041 Gio` sous Karatsuba).
2. **Garner CRT *in-place* sur $p_3$** : seuls `R_1` et `R_2` résident en RAM ; le troisième premier $p_3$ arrive par anneau pinné de `256 Mio` (`4 × 64 Mio`) et l'algorithme de Garner 192 bits + propagation de retenues écrit directement le carré final `S_a` (ou `S_c`) **par-dessus `R_1`** en parcours strictement croissant `i = 0 .. 2L-1`.
3. **Fusion Takahashi + streaming `"FIBC"` v1 pendant $p_3$ de $c^2$** : dès que $S_c[i]$ est émis par Garner, les 24 cœurs calculent simultanément `F(100B)[i] = 3*S_a[i] - 2*S_c[i] + 2` (flux LSW-first vers NVMe + `SHA-NI`) et `F(100B-1)[i] = S_a[i] + S_c[i]` (écrit par-dessus `S_a[i]` pour le `CHALLENGE`). Comme la partie fractionnaire Binet de `100B` (`0,900766`) fixe `bitlen` sans ambiguïté a priori, `SHA-256` démarre dès l'en-tête 24 octets (et l'exactitude du limbe de tête est re-vérifiée avant `COMMIT` ; en cas de divergence, abandon `exit 3`).

| Poste mémoire à `100B` (phase critique : calcul de $S_c = c^2$ après libération de `a`) | `C(i)` Direct $5\cdot 2^{28}$ | `C(ii-b)` Karatsuba $5\cdot 2^{27}$ | `C(iii)` Bailey $5\cdot 2^{28}$ |
|---|---:|---:|---:|
| **VRAM** : tampon(s) NTT + `d_in` + twiddles/contexte `0,60 Gio` (garde `13,51 Gio`) `[VÉRIFIÉ]` | **`10,60 Gio`** *(`d_in` hôte)* | **`12,62 Gio`** *(2-buf + `d_in` demi-opérande)* | **`<= 2,20 Gio`** *(tuiles)* |
| **RAM hôte** : `S_a` (`8,08`) + `c` (`4,04`) + accum./tampons `R_1, R_2` + pinné (`0,5`) | **`28,8 Gio`** | **`28,8 Gio`** | **`30,7 Gio`** *(matrice $N$)* |
| **Marge sous `.wslconfig memory=52GB`** (ou hôte Windows `63,4 Gio`) | `> 23 Gio` (`> 34 Gio`) | `> 23 Gio` (`> 34 Gio`) | `> 21 Gio` (`> 32 Gio`) |

> **Configuration WSL2 impérative** : le défaut WSL2 (`~31 Gio` `MemTotal`) laisse `< 2 Gio` de marge face au pic de `28,8 Gio` (risque d'OOM-killer noyau). Deux solutions propres existent : (1) ajouter `memory=52GB` dans `%USERPROFILE%\.wslconfig` (recommandé en premier recours), ou (2) exécuter l'orchestrateur/tampons RAM en natif Windows (`63,4 Gio`) couplé au worker CUDA natif Windows (`nvcc` MSVC).

#### 3.4.5 Pipeline asynchrone à 3 étages

```mermaid
flowchart LR
    subgraph GPU_C["Étage 1 — CUDA Stream Compute"]
        C1["NTT fwd + Sqr + NTT inv (p_{j+1})\nsur tampon VRAM (5,00 Gio 2-buf C(ii-b) / 10,00 Gio 1-buf C(i))"]
    end
    subgraph GPU_D["Étage 2 — CUDA Stream DMA PCIe"]
        D1["D2H pinné (p_j) depuis tampon VRAM A\n(blocs 64 Mio, double-buffering)"]
    end
    subgraph CPU_24["Étage 3 — 24 cœurs CPU (8P+16E, AVX2/BMI2/SHA-NI)"]
        H1["p_2 : Garner étape 1 (k_1) in-place\np_3 : Garner 192b + retenues tuilées\n+ fusion Takahashi + SHA-NI + NVMe FIBC"]
    end
    C1 -. "cudaEventRecord (tampon A prêt)" .-> D1
    D1 -. "ring pinné 256 Mio" .-> H1
```

- **Bilan de cadence de l'étage CPU [Projeté sur bandes passantes mesurées]** : Garner 192 bits + retenue exige `~18–20` cycles/limbe (`mulx`/`adcx`/`adox`, soit `~0,22 s` de calcul sur 24 cœurs) et `32–48` octets/limbe en DDR5 (`35–52 Go` sur `8,68 Go` = **`0,39–0,58 s`** à `89,4 Go/s` mesurés sur 24T), entièrement masqué par le calcul GPU (`~2,7 s`/carré). La propagation de retenues se parallélise sur 96 blocs L2 indépendants avec raccord séquentiel $O(1)$ (probabilité de traversée d'un limbe $2^{-64}$). En sortie de `100B`, le facteur limitant de vidage final est l'écriture NVMe durable `O_DIRECT+fsync` (`1,68 Go/s` mesurés en WSL2 `ext4.vhdx` → `5,17 s` pour `8,68 Go`, dont `~2,0–2,5 s` recouverts pendant $p_3$ de $c^2$, laissant `~2,7–3,2 s` de vidage final ; contre `1,43 s` en page cache à `6,06 Go/s`) et `SHA-256` (`SHA-NI` monocœur `~1,8–2,5 Go/s`, `~3,5–4,8 s` recouvert avec le flux `FIBC`). Les trames `1B`, `10B` et `50B` (`5,29 Go`) sont hachées et vidées en arrière-plan pendant les jalons suivants. Note : les limbes binaires de Fibonacci présentant une entropie `~8,00 bits/octet`, `--zstd` (RFC 8878) est quasi incompressible (`~1,00×`) et reste strictement opt-in.

#### 3.4.6 Projection consolidée sur `-list 1B,10B,50B,100B` **[Projeté sur mesures hôte du Dossier 01]**

| Étape du `Milestone DAG` (`Option C`) | Mode VRAM (garde `13,51 Gio`) | $T_{\text{GPU+PCIe}}$ hôte (`28,65 Go/s`, `asyncEngineCount=1`) |
|---|---|---:|
| `0 → 1B` (Takahashi) | 100 % in-VRAM (`< 0,5 Gio`) | `0,08 s` |
| `1B → 5B` (Quintupling $P_{\text{hi}}$) | 100 % in-VRAM (`< 1,5 Gio`) | `0,38 s` |
| `5B → 10B` (Doubling) | 100 % in-VRAM (`< 3,0 Gio`) | `0,49 s` |
| `10B → 50B` (Quintupling $P_{\text{hi}}$, $N \le 2^{29}$) | 2-buf (`7,5–10,0 Gio`), overlap `85,5 %` | `4,88 s` |
| `50B → 100B` (**`C(i)`** Direct $5\cdot 2^{28}$ / **`C(ii-b)`** Kara $5\cdot 2^{27}$) | `10,60 Gio` (1-buf) / `12,62 Gio` (2-buf + `d_in`) `[VÉRIFIÉ]` | **`8,22 s`** (`C(i)`) / `8,65 s` (`C(ii-b)`) |
| **Total DAG calcul + PCIe (`C(i)` / `C(ii-b)`)** | **Pic `10,60–12,62 Gio` VRAM / `28,80 Gio` RAM** | **`14,05 s`** (`C(i)`) / **`14,48 s`** (`C(ii-b)`) |
| *Comparaison : 4 Takahashi indépendants (`C(i)` / `C(ii-b)`)* | *Même moteur sans DAG* | *`20,42 s` (`-31,2 %`) / `20,85 s` (`-30,6 %`)* |
| **Total wall-to-wall estimé (+ `SHA-NI` / `PROOF` / NVMe `13,97 Go`)** | **Page cache (`6,06 Go/s`) / `O_DIRECT+fsync` (`1,68 Go/s`)** | **`~16–18 s` (cache) / `~18–21 s` (`fsync`)** |

---

### 3.5 Analyse mathématique : co-exécution $a^2$ (GPU) $\parallel$ $c^2$ (24 cœurs CPU) sur un pas de Takahashi

Soient $T_G$ le temps d'un carré sur GPU, $T_C = \rho\cdot T_G$ le temps du même carré sur les 24 cœurs CPU ($\rho = T_C / T_G$), et $\alpha \ge 1$ le facteur de contention DDR5 entre le DMA PCIe/Garner CRT du GPU et la NTT CPU (typiquement $\alpha \approx 1{,}15$). Comme la combinaison Takahashi ($F(2k-1) = S_a + S_c$, $F(2k+1) = 4 S_a - S_c \pm 2$) impose une barrière stricte attendant $S_a$ et $S_c$ :
- **GPU séquentiel** : $T_{\text{GPU}} = 2 T_G$ ;
- **Co-exécution $a^2$ (GPU) $\parallel$ $c^2$ (CPU)** : $T_{\text{coexec}} = \alpha\cdot\max(T_G, T_C) = \alpha\cdot\max(1, \rho)\cdot T_G$.

Le gain de vitesse vaut $G(\rho) = \frac{2}{\alpha\cdot\max(1, \rho)}$, d'où le critère exact d'accélération :
$$T_{\text{coexec}} < T_{\text{GPU}} \iff \rho < \frac{2}{\alpha} \approx 1{,}74 \quad (\text{et } \rho < 2 \text{ même sans contention})$$

| Régime d'échelle | Ratio $\rho = T_C / T_G$ (source) | $G(\rho)$ idéal ($\alpha=1$) | $G(\rho)$ réaliste ($\alpha=1{,}15$) | Verdict |
|---|---|---:|---:|---|
| `10M` | `~0,5–1,2×` *(CPU plus rapide avec lancement CUDA)* | — | — | **Exécuter sur CPU seul** (évite latence CUDA) |
| `100M`–`300M` | `~1,2–1,8×` **[Vérifié/Projeté]** | `1,11×`–`1,67×` | `0,97×`–`1,45×` | Fenêtre minuscule (`< 30 ms` absolus) ; complexité non rentable |
| `1B` | `~4–5×` *(FLINT `~0,55 s` vs `cuda-ntt ~0,12 s`)* | `0,40×`–`0,50×` | `0,35×`–`0,43×` | **Ralentit de `2,3×` à `2,9×`** |
| `10B` | **`6,96×` (FLINT) à `9,14×` (FibCPU)** **[Vérifié]** | `0,22×`–`0,29×` | `0,19×`–`0,25×` | **Ralentit de `4,0×` à `5,3×`** |
| `50B`–`100B` | **`~7–10×`** *(Opt B `~82 s` vs Opt C `~10–13 s`)* **[Projeté]** | `0,20×`–`0,29×` | `0,17×`–`0,25×` | **Ralentit de `4,0×` à `5,8×`** |

Même en délestant seulement `1` sous-tâche sur `6` (un des 6 passages premiers/Karatsuba sur CPU pendant que le GPU exécute les 5 autres), le seuil passe à $\alpha\rho < 6$, encore violé dès $\rho \ge 5{,}3$, tout en doublant l'empreinte DDR5 pour un second espace de travail NTT. **Conclusion** : à `1B..100B`, la co-exécution horizontale $a^2 \parallel c^2$ est **mathématiquement contre-productive** ; les 24 cœurs CPU doivent être entièrement dédiés au **pipeline vertical 3 étages** (Garner CRT 192 bits, retenues, Takahashi, `SHA-NI`, `zstd`, NVMe) et aux **branches secondaires indépendantes** du `Milestone DAG`.

---

### 3.6 Répartition optimale des langages par rôle

| Langage / Toolchain (hôte) | Rôle dans `FibCPUGPU` | Forces décisives | Limites / pourquoi pas ailleurs |
|---|---|---|---|
| **Go `1.27.4` (stdlib, `0-dep`)** | Orchestrateur CLI, planificateur `Milestone DAG`, protocole JSONL v2 (`< 2 Ko`), oracle Binet/`FastDoublingMod`, contrat `"FIBC"` v1 | Cohérence totale avec `FibCPU`/`FibGPU`/`tests`/`cockpit`, `0` dépendance tierce, compilation instantanée Win + Linux | Pas d'intrinsèques BMI2/AVX2 portables ni de pilotage CUDA direct ; GC pénalisant sur tampons multi-Gio |
| **C++20 / CUDA `13.0` (`sm_120`)** | Noyaux GPU NTT 4-step 3×64 bits (radices `{2,3,5}`), repliement 3-passes PTX, gestion streams/events/DMA pinné, repli Bailey hors-VRAM | Seule chaîne native Blackwell `sm_120` + PTX `mul.hi.u64`/`add.cc`/`sub.cc` ; réutilisation directe des motifs prouvés de `ntt_2p64.cu` | Couplage hôte/CUDA exigeant une frontière nette (JSONL v2 + mémoire partagée ou pipe pinné) |
| **Rust `1.99.1` (`rayon`, BMI2/ADX) ou C17 AVX2** | Étage CPU du pipeline 3 étages (Garner CRT 192 bits, retenues parallèles, fusion Takahashi, `SHA-NI`, écriture `FIBC` asynchrone) + moteur CPU secours Option B | Zéro GC, contrôle strict du layout mémoire `<= 29 Gio`, work-stealing P/E-cores (`rayon`), sûreté mémoire sur arithmétique pointeurs (Rust) ou liaison statique directe avec le worker C++/CUDA (C17/C++20) | Un pont FFI supplémentaire Go↔Rust↔CUDA coûte cher ; dans le worker GPU natif, intégrer l'étage Garner/Takahashi directement en **C++20/AVX2-BMI2** dans le même binaire que CUDA évite une 3e frontière de langage, et réserver Rust (ou C17) au moteur CPU pur / bibliothèque partagée si désiré |
| **C17 / FLINT `3.6.0`** | Référence CPU rapide jusqu'à `50B` (sous `.wslconfig >= 48GB`) et oracle croisé local `1M..10B` | Déjà compilé et validé dans `FibGPU/engines/cpu-flint` (`6,70 s` à `10B`) | Garde `10,5× S` bloque `100B` en local (`84,9 Gio > 63,4 Gio`) |
| **Mojo `1.1.0` (WSL)** | Expérimentation SIMD ponctuelle uniquement (non retenu pour le chemin critique) | Syntaxe numérique moderne (`def`, `raises`) | Cantonné à WSL2, sans écosystème Blackwell CUDA 13.0 / PTX 64 bits équivalent à `nvcc`, et frontière de déploiement injustifiée face à C++20/CUDA + Go |

---

## 4. Synthèse décisionnelle pour l'architecte

1. **Paliers exacts** : les 4 trames `1B, 10B, 50B, 100B` totalisent exactement **`13 971 618 624` octets (`13,9716 Go` / `13,0121 Gio`)**.
2. **Accélération algébrique (`Milestone DAG`)** : la chaîne `1B → 5B → 10B → 50B → 100B` avec **Quintupling $P_{\text{hi}}$-partagé** économise **`-35,83 %` d'éléments NTT** (`-35,10 %` de papillons, **`~-31 %` de temps mur**) vs 4 calculs indépendants, tout en livrant $F(n-1)$ pour la preuve `< 2 Ko` à chaque jalon.
3. **Architecture cible `100B` en local (`0 CU`)** : **Option C hybride** à 3 premiers 64 bits ($2^{64}-2^{32}+1$, $2^{64}-2^{40}+1$, $2^{64}-241\cdot 2^{32}+1$) sur limbes naturels base $2^{64}$ (`> 33,6` bits de marge CRT). Sur cet hôte (PCIe Gen 5 ×8 mesuré à `28,65 Go/s`, `asyncEngineCount = 1`, `14,69 Gio` libres → garde `13,51 Gio`), en phase 1 avant PoC-3, **`C(i)` direct $N = 5\cdot 2^{28}$ (`10,60 Gio` VRAM `[VÉRIFIÉ]`, `28,80 Gio` RAM hôte)** est à la fois le plus rapide et le plus simple (`14,05 s` calcul+PCIe, **`~16–21 s` wall-to-wall** pour les 4 jalons `13,97 Go`), avec **`C(ii-b)` (Karatsuba + $N = 5\cdot 2^{27}$, `12,62 Gio` double-tamponné + `d_in` demi-opérande `[VÉRIFIÉ]`, `14,48 s`)** qui passe en tête après recalibration PoC-3 (`5,09 s` / `8,53 s` DAG, Dossier 05), et **`C(iii)` (Bailey 4-step hors-VRAM, `<= 2,20 Gio` VRAM)** comme repli extensible vers `250B+` ($N = 3\cdot 2^{30}$).
4. **Règle d'or d'ordonnancement** : proscrire la co-exécution horizontale $a^2 \parallel c^2$ au-delà de `500M` ($\rho \ge 4\times$ ralentit toujours le pas), et exploiter les 24 cœurs exclusivement dans le **pipeline vertical 3 étages** et les branches secondaires du DAG, avec `.wslconfig memory=52GB` (ou worker natif Windows `63,4 Gio`).

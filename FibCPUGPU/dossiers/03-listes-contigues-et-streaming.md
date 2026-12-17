# Dossier 03 — Listes contiguës parallèles, mur quadratique $\Theta(N^2)$ et streaming `0..100B`

> **Projet `FibCPUGPU`** · Dossier technique 03 (`algo-stream`) · Cible locale `0 CU` (`Intel Core Ultra 9 275HX` 24 cœurs 8P+16E, `63,4 Gio` DDR5, `NVIDIA GeForce RTX 5080 Laptop GPU` `60 SMs` / `16 303 Mio` GDDR7 `sm_120`, WSL2 Ubuntu 24.04, GCC `13.3.0`, CUDA `13.0`, `zstd 1.5.6`).
> **Convention épistémique** : toute valeur qualifiée **[MESURÉ]** provient d'une exécution directe sur cet hôte (validée bit-à-bit par digest ou égalité de tampons) ; toute valeur qualifiée **[PROJETÉ]** est une dérivation analytique explicitement ancrée sur ces mesures.

---

## Résumé exécutif

1. **Mur quadratique $\Theta(N^2)$ démontré physiquement** : émettre la liste contiguë exacte complète `0..N` en limbes `uint64` impose un volume utile de **`43,39 Po`** (`1B`), **`4,34 Eo`** (`10B`), **`108,48 Eo`** (`50B`) et **`433,90 Eo`** (`100B`), soit un trafic mémoire naïf $3\times$ atteignant **`1,30 Zo`** (`1 301,70 Eo`) à `100B`. Sur cet hôte, même sans aucune écriture disque (calcul pur résident L1d à $4{,}38 \times 10^{10}$ additions de limbes/s **[MESURÉ]** sur 24 cœurs), `0..100B` exact exigerait **`39,25 ans` [PROJETÉ]** (`545,6 ans` en DDR5 saturée, `6 422 ans` sur NVMe). Une architecture réaliste **doit séparer** les sous-plages exactes bornées `[A..B]` (Mode 1), les checkpoints stridés `0, Δ, 2Δ, ..., N` (Mode 2) et le parcours intégral `0..N` en représentation bornée $O(1)$ par terme (Mode 3).
2. **Mode 1 — Sous-plages exactes `[A..B]` (`L1-Tiled Limb-Stripe Addition`)** : à l'échelle `1B` (`10 847 530` limbes = `86,78 Mo`/terme), le tuilage par tranches de `1 024` limbes (`16 Kio`/paire, résident L1d sur P-cores et E-cores) par blocs de `256`–`512` termes passe sur 24 threads de **`288,0 termes/s`** (`74,98 Go/s` DDR5 saturée, boucle naïve `u128` de [`takahashi.cu`](../../FibGPU/engines/cuda/src/takahashi.cu)) à **`4 036,4 termes/s`** (**`1 050,83 Go/s` effectifs** pour seulement `2,74 Go/s` DDR5) **[MESURÉ]** — soit **`14,0×`** face au naïf 24 threads et **`52,2×`** face au naïf mono-thread (`77,3 termes/s`), avec validation bit-à-bit `PASS`.
3. **Mode 3 — Parcours intégral `0..100B` en $O(1)$ par terme (`mod-stream` & `sci-stream`)** : exécuté réellement jusqu'à **`N = 100B`** ($10^{11}$ termes) sur cet hôte avec concordance bit-à-bit des digests XOR entre CPU 24 threads AVX2 et GPU RTX 5080 :
   - **`mod-stream` calcul pur (`-format none`) à `100B`** **[MESURÉ]** : **`36,43 ms`** (`2 744,8 Gterms/s`) sur RTX 5080 en `BlockAdd mod 2^64`, **`45,36 ms`** (`2 204,4 Gterms/s`) en `mod 10^9+7`, **`97,89 ms`** (`1 021,5 Gterms/s`) en `mod 2^61-1`, **`101,55 ms`** (`984,8 Gterms/s`) en CRT 2×32 (`10^9+7, 998244353`), et **`310,34 ms`** (`322,2 Gterms/s`) sur CPU 24T AVX2. En écriture VRAM coalescée (`8,00 Go` pour `1B`), **`Warp-Coalesced Matrix Leapfrog Q^32`** atteint **`103,54 Gterms/s` (`828,3 Go/s` GDDR7)** **[MESURÉ]**, soit **`8,26×`** plus rapide qu'une écriture `BlockAdd` non coalescée (`100,2 Go/s`), avec `0` octet de shared memory.
   - **`sci-stream` calcul pur avec ancrage réel `BigFloat<4>` 256 bits à `100B`** **[MESURÉ]** : **`333,54 ms`** (`299,8 Gterms/s`) en `u128` et **`479,73 ms`** (`208,5 Gterms/s`) en `u192` sur RTX 5080 (vs `6,34`–`6,59 Gterms/s` sur CPU 24T). Nous prouvons que le dilemme du fabricant de tables (TMD) impose une mantisse `u192` (ou garde d'intervalle + départage `BigFloat<8>`) avec ancrage `BigFloat<4>` (`>= 225` bits exacts à `100B`) et $L_{\text{anchor}} = 2^{18}$ (`262 144`, troncature) ou $2^{20}$ (`1 048 576`, RNE) pour garantir **0 dérive d'arrondi sur `100B` termes pour `precision <= 34`**.

---

## 1. Démonstration du mur quadratique $\Theta(N^2)$ de la liste exacte `0..N`

### 1.1 Dimensionnement exact des paliers et somme asymptotique des limbes

D'après la formule de Binet $F(k) = \frac{\varphi^k - (-\varphi)^{-k}}{\sqrt{5}}$ avec $\varphi = \frac{1+\sqrt{5}}{2}$, $\log_2(\varphi) = 0{,}69424191363061730\ldots$ et $\frac{1}{2}\log_2(5) = 1{,}16096404744368117\ldots$ :
- Pour tout $k \ge 4$ (les seuls termes de Fibonacci puissances de 2 étant $F(1)=1, F(2)=1, F(3)=2, F(6)=8$ par Bugeaud–Mignotte–Siksek 2006, et $\frac{\varphi^6}{\sqrt{5}} = 8{,}0249 > 8$), la longueur binaire exacte vaut :
  $$\text{bitlen}(F(k)) = \left\lfloor k \log_2(\varphi) - \tfrac{1}{2}\log_2(5) \right\rfloor + 1$$
- Le nombre exact de limbes `uint64` vaut $L(k) = \lceil \text{bitlen}(F(k))/64 \rceil = \lfloor (k\log_2\varphi - \frac{1}{2}\log_2 5)/64 \rfloor + 1$ (identité vérifiée exhaustivement par script sur $k = 2\ldots 9\,999$, `0` écart).

| Palier | $N$ | `bitlen` exact | Limbes `uint64` $L(N)$ | Charge utile brute ($8 L(N)$) | Trame `"FIBC"` v1 ($+24$ o) |
|---|---:|---:|---:|---:|---:|
| **`1B`** | `1 000 000 000` | `694 241 913` | `10 847 530` | `86,780 Mo` (`82,760 Mio`) | `86 780 264 o` |
| **`10B`** | `10 000 000 000` | `6 942 419 136` | `108 475 299` | `867,802 Mo` (`827,601 Mio`) | `867 802 416 o` |
| **`50B`** | `50 000 000 000` | `34 712 095 681` | `542 376 496` | `4 339,012 Mo` (`4 138,004 Mio`) | `4 339 011 992 o` |
| **`100B`** | `100 000 000 000` | `69 424 191 362` | `1 084 752 991` | `8 678,024 Mo` (`8 276,009 Mio`) | `8 678 023 952 o` |

Considérons maintenant le volume binaire cumulé de la liste contiguë exacte complète `0..N` :
$$V_{\text{ceil}}(N) = \sum_{k=0}^{N} \left\lceil \frac{k \log_2(\varphi)}{64} \right\rceil \times 8 \text{ octets}$$
Posons $\alpha = \frac{\log_2(\varphi)}{64} \approx 0{,}010847529900478395$. Comme $\alpha$ est irrationnel, la suite des parties fractionnaires $\{k\alpha\}$ est équirépartie sur $(0, 1)$ (théorème de Weyl), d'espérance $\frac{1}{2}$ ; ainsi $\lceil k\alpha \rceil = k\alpha + (1 - \{k\alpha\})$ donne :
$$\sum_{k=0}^{N} \lceil k\alpha \rceil = \alpha \frac{N(N+1)}{2} + \frac{N}{2} + o(N)$$
d'où l'expression asymptotique exacte à l'ordre quadratique et linéaire :
$$V_{\text{ceil}}(N) = \frac{\log_2(\varphi)}{16}\, N^2 + \left(4 + \frac{\log_2(\varphi)}{16}\right) N + o(N) \approx 0{,}0433901196019\, N^2 \text{ octets}$$
L'écart entre la somme majorante $\lceil k\alpha \rceil \times 8$ et la somme exacte Binet $L(k) \times 8$ vaut $\frac{\frac{1}{2}\log_2(5)}{64} \times 8 N \approx 0{,}14512\, N$ octets (soit `14,51 Go` à `100B`, une différence relative de $3{,}34 \times 10^{-11}$). De même, les en-têtes `"FIBC"` v1 (`24 o` par trame) ajoutent $24(N+1)$ octets (`24 Go` à `1B`, `2,40 To` à `100B`, soit $5{,}5 \times 10^{-9}$ du volume total).

### 1.2 Trafic mémoire $3\times$ et bornes physiques sur cet hôte

Dans l'implémentation actuelle de [`FibCPU/internal/fibonacci/list.go`](../../FibCPU/internal/fibonacci/list.go) (`ComputeRange`) et [`FibGPU/engines/cuda/src/takahashi.cu`](../../FibGPU/engines/cuda/src/takahashi.cu) (`run_cuda_list_range` / `add_limbs_inplace`), chaque pas $F(k+1) = F(k) + F(k-1)$ lit deux opérandes (`a`, `b`) et réécrit `a` en place, générant un **trafic mémoire $3\times$** égal à $T_{3\times}(N) = 3 \cdot V_{\text{ceil}}(N)$ dès que $2 \cdot 8 L(k)$ dépasse le cache L3 (`36 Mio`, soit dès $k \approx 2{,}17 \times 10^8$).

Les durées ci-dessous **[PROJETÉ]** ancrent les sommes analytiques sur les 4 débits réellement **[MESURÉ]** sur cet hôte dans ce dossier :
- **DDR5 24 threads (boucle naïve `_addcarry_u64`)** : `75,60 Go/s` **[MESURÉ]** ;
- **GDDR7 RTX 5080 (écriture coalescée `Leapfrog Q^32`)** : `828,3 Go/s` **[MESURÉ]** ;
- **Calcul pur L1d 24 cœurs (`L1-Tiled`, `0` trafic DRAM)** : $4{,}3785 \times 10^{10}$ additions de limbes 64 bits/s **[MESURÉ]** ;
- **NVMe séquentiel WSL2 (`O_DIRECT + fsync`)** : `2,141 Go/s` (`2 141,1 Mo/s`) **[MESURÉ]**.

| Palier $N$ | Volume utile $V(N)$ (SI / IEC) | Trafic mémoire $3\times$ (SI) | Durée DDR5 $3\times$ (`75,6 Go/s`) **[PROJETÉ]** | Durée GDDR7 $3\times$ (`828,3 Go/s`) **[PROJETÉ]** | Plancher ALU L1d 24T (`0` DRAM) **[PROJETÉ]** | Durée écriture NVMe $1\times$ (`2,14 Go/s`) **[PROJETÉ]** |
|---|---:|---:|---:|---:|---:|---:|
| **`1B`** | **`43,39 Po`** (`38,54 Pio`) | **`130,17 Po`** (`0,130 Eo`) | `19,93 jours` | `1,82 jour` | `1,43 jour` | `234,6 jours` |
| **`10B`** | **`4,34 Eo`** (`3,76 Eio`) | **`13,02 Eo`** | `5,46 ans` | `181,9 jours` | `143,4 jours` | `64,2 ans` |
| **`50B`** | **`108,48 Eo`** (`94,09 Eio`) | **`325,43 Eo`** | `136,4 ans` | `12,45 ans` | `9,81 ans` | `1 605 ans` |
| **`100B`** | **`433,90 Eo`** (`376,35 Eio`) | **`1 301,70 Eo`** (`1,30 Zo`) | `545,6 ans` | `49,80 ans` | **`39,25 ans`** | **`6 422 ans`** |

**Conclusion physique irréfutable** : l'impossibilité de `0..N` exact n'est pas seulement un mur de stockage (`433,9 Eo` >> parc mondial d'exaoctets) ni un mur DRAM (`1,30 Zo`), c'est **aussi un mur silicium $\Theta(N^2)$** ($5{,}424 \times 10^{19}$ instructions `adc` à `100B`, soit `39,25 ans` même dans un cache L1d infini sur 24 cœurs). Toute conception sérieuse de `FibCPUGPU` doit donc exposer **trois modes distincts** aux complexités incompatibles :

| Mode | Contrat d'entrée | Représentation par terme | Complexité totale | Usage cible |
|---|---|---|---|---|
| **Mode 1** | Sous-plage exacte `[A..B]` ($W = B-A+1$ borné) | Exacte `"FIBC"` v1 ou `sci` `O(1)` | $\Theta(W \cdot B)$ + $P$ amorçages $O(M(B))$ | Fenêtres locales exactes (ex. `1B..1B+4096`) |
| **Mode 2** | Grille stridée `0, Δ, 2Δ, ..., N` ($M$ jalons) | Exacte `"FIBC"` v1 / `sci` | $\Theta(M \cdot L_N \log \min(L_\Delta, L_N))$ | Checkpoints exacts, audit, reprise |
| **Mode 3** | Parcours intégral `0..N` (`1B..100B`) | Bornée $O(1)$ (`sci-stream` / `mod-stream`) | **$\Theta(N)$ strict** ($O(1)$ RAM/thread) | Parcours complet `0..100B` en `< 0,5 s` GPU |

---

## 2. Mode 1 — Sous-plages exactes `[A..B]` : tuilage parallèle et `L1-Tiled Limb-Stripe Addition`

### 2.1 Limite de l'existant et principe du tuilage L1d

Dans `FibCPU` (`list.go`) et `FibGPU` (`takahashi.cu`), `ComputeRange` est **mono-thread** et parcourt l'intégralité des deux tampons roulants `A` et `B` (`173,56 Mo` à `1B`, `1,74 Go` à `10B`, `17,36 Go` à `100B`) à chaque terme. Comme la paire excède le cache L3 (`36 Mio`), chaque addition réévince la totalité des deux opérandes et sature la DDR5. Pire : une parallélisation naïve en $P = 24$ tuiles indépendantes `[A_p..B_p]` partage le même bus DDR5 (`~75,6 Go/s`) et plafonne à un gain de **`3,0×–3,7×`** sur 24 cœurs.

L'algorithme **`L1-Tiled Limb-Stripe Addition`** (blocage temporel par front d'onde de retenues) renverse les boucles : au lieu d'itérer sur les termes puis sur les limbes, il avance un bloc de $K$ termes consécutifs (`K` pair, ex. `128`, `256`, `512`) **tranche par tranche** de $S$ limbes résidentes en cache L1d :

```text
Entrée : paire (A, B) de longueur L_in, bloc K pair (ex. 256), tranche S (ex. 1024 limbes = 8 Kio)
1. Pré-dimensionner L_work = L_in + ceil(K / 64) + 4 (absorbe la croissance ~K*0,01085 limbes),
   mettre à zéro la queue [L_in .. L_work - 1].
2. Allouer un vecteur de K retenues 1-bit : uint8_t carries[K] = {0} (256 octets, en L1d).
3. Allouer deux tampons alignés 64 o sur la pile : ta[S], tb[S] (2 * S * 8 = 16 Kio pour S=1024).
4. Pour off = 0, S, 2S, ... < L_work :
     len = min(S, L_work - off)
     Charger ta[0..len-1] <- A[off..], tb[0..len-1] <- B[off..]   (1 seule lecture DDR5)
     Pour t = 0, 2, 4, ..., K-2 :
       carries[t]   = adc_chain(ta, tb, len, carries[t])         // ta += tb (en L1d pur)
       carries[t+1] = adc_chain(tb, ta, len, carries[t+1])       // tb += ta (en L1d pur)
       Si dernière tranche (off + len == L_work) et format == sci :
         Capturer les 8 limbes de tête de ta et tb -> format_sci_from_top_window() en O(1)
     Écrire A[off..] <- ta[0..len-1], B[off..] <- tb[0..len-1]   (1 seule écriture DDR5)
5. Post-condition : tous les carries[0..K-1] == 0 ; tronquer les limbes de tête nuls.
```

**Réduction analytique du trafic DRAM** :
- Boucle naïve pour $K$ termes : $3 K \cdot (8 L)$ octets DDR5.
- `L1-Tiled` pour $K$ termes (en `-format none` ou `-format sci`) : $4 \cdot (8 L)$ octets DDR5 (`2` lectures + `2` écritures par tranche).
- **Facteur de réduction DRAM** : $\frac{3K}{4}$, soit **`96×`** pour $K = 128$, **`192×`** pour $K = 256$ et **`384×`** pour $K = 512$ !

**Dimensionnement L1d sur topologie hybride 8P + 16E (`Core Ultra 9 275HX`)** :
Les P-cores (`Lion Cove`) disposent de `48 Kio` L1d/cœur, tandis que les E-cores (`Skymont`) disposent de `32 Kio` L1d/cœur (`lscpu` rapporte `1,1 Mio` sur 24 instances). Une tranche de `S = 2 048` limbes (`16 Kio` × 2 = `32 Kio`) remplit 100 % du L1d d'un E-core (évictions de pile/retenues), alors que **`S = 1 024` limbes (`8 Kio` × 2 = `16 Kio`)** tient confortablement dans la moitié du L1d de tous les cœurs P et E.

### 2.2 Résultats du micro-benchmark réel (`N = 1B`, `10 847 530` limbes = `86,78 Mo`)

Prototype C11/OpenMP compilé sous WSL2 (`gcc 13.3.0 -O3 -march=native -fopenmp`, puis supprimé). Validation préalable d'exactitude bit-à-bit sur `100 000` limbes × `256` termes entre la réplique exacte de `add_limbs_inplace` (`takahashi.cu`) et `run_l1_striped_block` : **`PASS`** (`la = lb = 100 003`, `memcmp == 0`).

#### Résultats 1 thread (`173,56 Mo` par paire) **[MESURÉ]**

| Variante | Pas mesurés | Temps | Débit | BP logique effective ($3\times$) | BP DDR5 réelle | Gain vs naïf `u128` 1T |
|---|---:|---:|---:|---:|---:|---:|
| Naïf `u128` (réplique `takahashi.cu`) | `32` | `0,4142 s` | `77,3 termes/s` | `20,11 Go/s` | `20,11 Go/s` | `1,00×` |
| Naïf `_addcarry_u64` (déroulé ×4) | `32` | `0,3358 s` | `95,3 termes/s` | `24,81 Go/s` | `24,81 Go/s` | `1,23×` |
| `L1-Tiled` (`S = 1 024`, `K = 64`) | `128` | `0,4271 s` | `299,7 termes/s` | `78,03 Go/s` | `1,63 Go/s` | `3,88×` |
| `L1-Tiled` (`S = 1 024`, `K = 128`) | `256` | `0,8449 s` | `303,0 termes/s` | `78,89 Go/s` | `0,82 Go/s` | `3,92×` |
| **`L1-Tiled` (`S = 1 024`, `K = 256`)** | `256` | `0,8446 s` | **`303,1 termes/s`** | **`78,91 Go/s`** | **`0,41 Go/s`** | **`3,92×`** |
| `L1-Tiled` (`S = 1 024`, `K = 512`) | `512` | `2,0996 s` | `243,9 termes/s`\* | `63,48 Go/s` | `0,17 Go/s` | `3,16×` |
| `L1-Tiled` (`S = 2 048`, `K = 128`) | `256` | `1,0805 s` | `236,9 termes/s` | `61,68 Go/s` | `0,64 Go/s` | `3,06×` |
| `L1-Tiled` (`S = 2 048`, `K = 256`) | `256` | `0,9131 s` | `280,4 termes/s` | `72,99 Go/s` | `0,38 Go/s` | `3,63×` |
| `L1-Tiled` (`S = 2 048`, `K = 512`) | `512` | `1,7225 s` | `297,2 termes/s` | `77,39 Go/s` | `0,20 Go/s` | `3,84×` |

*\*Note : la baisse ponctuelle à `K = 512` en mono-thread (`2,10 s`) reflète la baisse de fréquence turbo / migration P→E sous WSL2 sans épinglage ; en charge soutenue 24 threads ci-dessous, `S = 1 024, K = 512` atteint le maximum absolu.*

#### Résultats 24 threads — 24 tuiles parallèles (`4,17 Go` en RAM) **[MESURÉ]**

| Variante (24 threads) | Termes totaux | Temps | Débit agrégé | BP logique effective | BP DDR5 réelle | Gain vs naïf 24T | Gain vs naïf 1T |
|---|---:|---:|---:|---:|---:|---:|---:|
| Naïf `u128` (`takahashi.cu`, 24T) | `192` | `0,6667 s` | `288,0 termes/s` | `74,98 Go/s` | `74,98 Go/s` | `1,00×` | `3,73×` |
| Naïf `_addcarry_u64` (24T) | `192` | `0,6612 s` | `290,4 termes/s` | `75,60 Go/s` | `75,60 Go/s` | `1,01×` | `3,76×` |
| `L1-Tiled` (`S = 1 024`, `K = 128`) | `3 072` | `0,7877 s` | `3 900,2 termes/s` | `1 015,38 Go/s` | `10,58 Go/s` | `13,54×` | `50,46×` |
| **`L1-Tiled` (`S = 1 024`, `K = 256`)** | `6 144` | `1,5269 s` | **`4 023,7 termes/s`** | **`1 047,54 Go/s`** | **`5,46 Go/s`** | **`13,97×`** | **`52,05×`** |
| **`L1-Tiled` (`S = 1 024`, `K = 512`)** | `12 288` | `3,0443 s` | **`4 036,4 termes/s`** | **`1 050,83 Go/s`** | **`2,74 Go/s`** | **`14,01×`** | **`52,22×`** |
| `L1-Tiled` (`S = 2 048`, `K = 128`) | `3 072` | `0,7889 s` | `3 894,0 termes/s` | `1 013,77 Go/s` | `10,56 Go/s` | `13,52×` | `50,38×` |
| `L1-Tiled` (`S = 2 048`, `K = 256`) | `6 144` | `1,5830 s` | `3 881,2 termes/s` | `1 010,42 Go/s` | `5,26 Go/s` | `13,48×` | `50,21×` |
| `L1-Tiled` (`S = 2 048`, `K = 512`) | `12 288` | `3,2358 s` | `3 797,5 termes/s` | `988,65 Go/s` | `2,57 Go/s` | `13,19×` | `49,13×` |

**Enseignements clés** :
- Le tuilage L1d brise totalement le mur DDR5 : la bande passante logique dépasse **`1,05 To/s`** (**`13,9×`** la DDR5 saturée) pour `2,74 Go/s` de trafic DRAM réel (`3,6 %` de la capacité du bus).
- `S = 1 024` (`16 Kio`/paire) bat systématiquement `S = 2 048` (`32 Kio`/paire) sur 24 threads (`4 036` vs `3 798 termes/s`) car les 16 E-cores ne saturent plus leur L1d de `32 Kio`. La configuration recommandée est **`S = 1 024`, `K = 256`** (`4 024 termes/s`, empreinte pile `16,3 Kio`/thread, latence de bloc `63,6 ms`).
- **Projection aux autres paliers [PROJETÉ]** (l'addition étant strictement $O(L_N)$ en L1d, avec budget RAM par tuile de $2 \times 8 L_N$) :
  - `100M` (`8,68 Mo`/terme, `417 Mo` pour 24 tuiles) : `~40 300 termes/s` ;
  - `1B` (`86,78 Mo`/terme, `4,17 Go` pour 24 tuiles) : **`4 024 termes/s` [MESURÉ]** ;
  - `10B` (`867,8 Mo`/terme) : `12` tuiles (`20,8 Go` RAM, `8P+4E`, compatible WSL2 `31 Gio` par défaut) : **`~240–280 termes/s`** ; `24` tuiles (`41,7 Go` RAM, sous `.wslconfig memory=52GB`) : **`~402 termes/s`** ;
  - `50B` (`4,34 Go`/terme, `4` tuiles = `34,7 Go` RAM) : `~13,4`–`20 termes/s` ;
  - `100B` (`8,68 Go`/terme, `2` tuiles = `34,7 Go` RAM) : `~5`–`7 termes/s`.

### 2.3 Amorçage parallèle des $P$ tuiles et double tamponnage E/S ordonné

#### Seuil de rentabilité du partitionnement en $P$ tuiles
Pour une plage `[A..B]` de largeur $W = B - A + 1$, partitionner en $P$ tuiles exige $P - 1$ amorçages Fast Doubling supplémentaires $(F(A_p), F(A_p+1))$.
- **Arbitrage amorçage à `1B`** : sur RTX 5080, un amorçage `cuda-ntt` coûte `~0,15–0,20 s` compute (`0,48 s` wall avec pont WSL, [`analyse-comparative-et-decision.md`](../../architecture/analyse-comparative-et-decision.md)) ; sur CPU, `cpu-flint` coûte `~0,6 s` (`24` amorçages sur GPU en pipeline coûtent `~3,6 s`). Face au gain `1T -> 24T` (`303 -> 4 024 termes/s`), les $P$ tuiles deviennent rentables dès :
  $$W > W_{\min}(P) \approx \frac{(P-1)\cdot T_{\text{seed}}(B)}{\frac{1}{R_{\text{1T}}} - \frac{1}{R_{P\text{T}}}}$$
  À `1B` avec amorçage GPU (`~0,18 s`/tuile, `P = 24`), $W_{\min} \approx \frac{4{,}1\text{ s}}{3{,}30 - 0{,}25\text{ ms/terme}} \approx \mathbf{1\,350\text{ termes}}$ **[PROJETÉ]**. Sous ce seuil (ex. plage courte `W <= 1 024` à `1B`), on lance **1 seule tuile `L1-Tiled`** (0 amorçage supplémentaire, `303 termes/s`, soit `3,38 s` pour `1 024` termes, déjà `3,9×` plus vite que l'existant) — ou, en minimisant $(P-1)\,T_{\text{seed}} + W / (P \cdot \bar{R})$, un nombre optimal de tuiles $P_{\text{opt}} = \min\bigl(24, \max\bigl(1, \lfloor\sqrt{W / (\bar{R} \cdot T_{\text{seed}})}\rfloor\bigr)\bigr)$ où $\bar{R} = R_{P\text{T}}/P$ est le débit moyen par tuile (`~168 termes/s` à `1B` sur 8P+16E, équivalent à $\sqrt{W \cdot t_{\text{tuile}} / T_{\text{seed}}}$ avec $t_{\text{tuile}} = 1/\bar{R}$).
- **Raccourci d'amorçage pour fenêtres étroites ($W \ll A$)** : plutôt que $P$ Fast Doublings indépendants depuis $0$, le worker GPU amorce $(F(A), F(A+1))$ une seule fois puis génère les $P-1$ autres têtes de tuile $A_p = A + p \cdot \Delta_{\text{tile}}$ par produit matriciel asymétrique $Q^{\Delta_{\text{tile}}}$ (voir Mode 2, §3), qui coûte jusqu'à `5×` moins cher lorsque $\Delta_{\text{tile}} < 0{,}01 A$ !

#### Architecture de double tamponnage E/S ordonné (`-format bin` / `-format sci`)
Les $P$ travailleurs calculent en parallèle hors ordre, alors que le flux `"FIBC"` v1 ou `sci` doit être émis dans l'ordre strict $A, A+1, \dots, B$ :
1. **Anneau de réordonnancement borné (`Ordered Ring Buffer`)** : un canal de $2P$ emplacements indexés par `seq_id = 0, 1, 2, ...` relie les $P$ travailleurs à un thread écrivain unique. Chaque bloc produit de `K` termes est publié dans le slot `seq_id % (2P)` ; l'écrivain consomme strictement `next_seq`, appelle `write(2)` aligné 4 Kio (`O_DIRECT` ou tampon 4 Mio), puis libère le slot (contrepression bornant la mémoire E/S à $2P \times \text{taille\_bloc}$).
2. **Séparation stricte `-format sci` vs `-format bin` (`"FIBC"` v1)** :
   - En **`-format sci`** (`21–49 o`/terme), un bloc de `K = 256` termes pèse `< 13 Kio` (`< 600 Kio` pour $2P = 48$ slots). L'E/S (`0,2 Mo/s` à `4 024 termes/s`) est totalement masquée derrière le calcul `L1-Tiled`.
   - En **`-format bin` (`"FIBC"` v1 exact)**, un terme à `1B` pèse `86,78 Mo`. Comme les limbes de Fibonacci ont une entropie de Shannon maximale (~`8 bits/octet`, incompressibles : ratio `zstd = 1,0000×` **[MESURÉ]** au §4.4), la vitesse d'émission exacte est **strictement bornée par le disque NVMe** : à `2,141 Go/s` (`O_DIRECT` **[MESURÉ]**), l'écriture plafonne à **`24,7 termes/s`** à `1B` (`2,47 termes/s` à `10B`, `0,25 terme/s` à `100B`) — soit `163×` plus lent que `L1-Tiled` 24T ! En mode `-format bin`, on réduit donc $K$ à `1`–`2` termes par slot (double tampon de `2 × 86,8 Mo` = `174 Mo` par producteur actif, `2` producteurs suffisent déjà à saturer le NVMe) et on évite la transposition coûteuse de $K$ termes complets en RAM.

---

## 3. Mode 2 — Liste stridée / checkpoints exacts `0, Δ, 2Δ, ..., N`

Soit la grille régulière $k_m = m \cdot \Delta$ pour $m = 0, 1, \dots, M$ ($M = \lfloor N/\Delta \rfloor$). Produire chaque checkpoint exact en format `"FIBC"` v1 ou `sci` peut suivre trois stratégies : (A) addition `L1-Tiled` pas à pas, (B) avancée matricielle $Q^\Delta$, ou (C) Fast Doublings parallèles indépendants (ou DAG d'indices).

### 3.1 Identité exacte à 3 produits asymétriques pour $Q^\Delta$

Une multiplication naïve par $Q^\Delta = \begin{pmatrix} F(\Delta+1) & F(\Delta) \\ F(\Delta) & F(\Delta-1) \end{pmatrix}$ demande 4 produits. En exploitant la symétrie $F(\Delta+1) = F(\Delta) + F(\Delta-1)$ et $F(\Delta-1) - F(\Delta) = -F(\Delta-2)$, l'avancée $(F(n), F(n+1)) \mapsto (F(n+\Delta), F(n+\Delta+1))$ se ramène à **3 produits asymétriques** ($L_n \times L_\Delta$ limbes) :
$$\begin{aligned}
M_1 &= F(\Delta)\cdot\bigl(F(n) + F(n+1)\bigr), & M_2 &= F(\Delta-2)\cdot F(n), & M_3 &= F(\Delta-1)\cdot F(n+1), \\
F(n+\Delta) &= M_1 - M_2, & F(n+\Delta+1) &= M_1 + M_3.
\end{aligned}$$
*(Identité vérifiée exhaustivement par script sur tous les couples $n \in [0, 49]$, $\Delta \in [2, 49]$ : `PASS`.)*

De plus, sur une grille de $M$ checkpoints à pas constant $\Delta$ :
1. Les trois transformées NTT avant $\widehat{F}(\Delta-2), \widehat{F}(\Delta-1), \widehat{F}(\Delta)$ de taille $2 L_\Delta$ ne sont **précalculées qu'une seule fois** pour toute la grille.
2. Par linéarité de la NTT, $\widehat{F(n)+F(n+1)} = \widehat{F}(n) + \widehat{F}(n+1)$ : chaque bloc de taille $L_\Delta$ de la convolution *overlap-add* ne demande que **2 NTT avant + 3 NTT inverses** de taille $2 L_\Delta$ (soit $5$ NTT de longueur $2 L_\Delta$ sur $\lceil L_n / L_\Delta \rceil$ blocs, coût $10 \cdot L_n \log_2(2 L_\Delta)$).

### 3.2 Points de bascule analytiques $\Delta^*_1$ et $\Delta^*_2$ selon la densité

En comparaison, un Fast Doubling Takahashi depuis $0$ exécute $2$ élévations au carré par bit (2 NTT avant + 2 NTT inverses de taille $L_n / 2^j$ à l'étape $j$), dont la série géométrique vaut $\approx 8 \cdot L_n \log_2(L_n)$. L'égalité $10 \log_2(2 L_\Delta) = 8 \log_2(L_n)$ fixe le seuil asymptotique exact :
$$L_\Delta^* = \frac{1}{2}\, L_n^{0{,}8} \qquad \Longleftrightarrow \qquad \Delta^*_2 \approx \frac{32}{\log_2(\varphi)}\, L_n^{0{,}8}$$

| Palier $N$ | $L_N$ (limbes) | Régime 1 : `L1-Tiled` additif | Régime 2a : $Q^\Delta$ scalaire 1 limbe | Régime 2b : $Q^\Delta$ NTT *overlap-add* | Bascule $\Delta^*_2$ (`Q^\Delta` = Fast Doubling) **[PROJETÉ]** | Régime 3 : Fast Doubling parallèle / DAG |
|---|---:|---|---|---|---|---|
| **`100M`** | `1 084 753` | `1 <= Δ <= 12` | `13 <= Δ <= 92` | `93 <= Δ < 3,10M` | `3 104 000` (`3,10 %` de $N$) | `Δ >= 3,10M` |
| **`1B`** | `10 847 530` | `1 <= Δ <= 12` | `13 <= Δ <= 92` | `93 <= Δ < 19,58M` | `19 584 000` (`1,96 %` de $N$) | `Δ >= 19,58M` |
| **`10B`** | `108 475 299` | `1 <= Δ <= 12` | `13 <= Δ <= 92` | `93 <= Δ < 123,6M` | `123 567 000` (`1,24 %` de $N$) | `Δ >= 123,6M` |
| **`100B`** | `1 084 752 991` | `1 <= Δ <= 12` | `13 <= Δ <= 92` | `93 <= Δ < 779,7M` | `779 657 000` (`0,78 %` de $N$) | `Δ >= 779,7M` |

**Règles opérationnelles d'arbitrage** :
- **Sous-régime `13 <= Δ <= 92` ($L_\Delta = 1$ limbe)** : $F(\Delta) < 2^{64}$ tient dans un seul registre ; 3 produits scalaires `mulx` (`~9 cycles/limbe`) battent `Δ` additions (`1 cycle/limbe`) dès $\Delta \ge 12$–`16`, et peuvent eux aussi être **tuilés en L1d** (propagation de retenues 64 bits au lieu de 1 bit).
- **Parallélisme et GPU** : $Q^\Delta$ étant séquentiel le long d'une chaîne, on partitionne les $M$ checkpoints en $P$ sous-chaînes amorcées par $P$ Fast Doublings dès que $M \ge 4P$. Si $M < 4P$ ou si $\Delta \ge \Delta^*_2$, les Fast Doublings parallèles (ou le `Milestone DAG` détaillé dans [`02-algorithmes-exacts-100b.md`](02-algorithmes-exacts-100b.md)) l'emportent en parallélisme et en simplicité. Sur GPU `cuda-ntt`, les petits blocs $2 L_\Delta < 2^{14}$ doivent être groupés en *batched NTT* pour saturer les `60 SMs` de la RTX 5080.
- **Volume cumulé des checkpoints `"FIBC"` v1** : $V_{\text{chk}} \approx \frac{M}{2} \cdot 8 L_N$. Par exemple, `100` checkpoints jusqu'à `100B` ($\Delta = 1\text{B}$) occupent `~434 Go` sur disque (`~203 s` NVMe `O_DIRECT` **[PROJETÉ]**) ; en `-format sci`, le volume retombe à `~5 Ko`.

---

## 4. Mode 3 — Parcours intégral `0..100B` en représentation bornée $O(1)$ (`sci-stream` & `mod-stream`)

Pour parcourir les `100 000 000 001` termes `0..100B` en temps réel (`< 1 s` en calcul pur), la taille par terme doit être **strictement constante $O(1)$**, ramenant la complexité de $\Theta(N^2)$ à **$\Theta(N)$** avec une empreinte RAM constante par thread.

### 4.1 `sci-stream` : virgule fixe normalisée, preuve de dérive et calcul exact de $L_{\text{anchor}}$

#### Représentation et récurrence branchless
Chaque terme $F(k)$ ($k \ge 4$) est représenté par une mantisse normalisée de $W$ bits et un exposant binaire exact `uint64_t` :
$$x_k = (m_k, e_k), \qquad m_k \in [2^{W-1},\, 2^W - 1], \qquad \widehat{F}(k) = m_k \cdot 2^{e_k - (W-1)}$$
où $e_k = \text{bitlen}(F(k)) - 1$. Comme $1 < F(k)/F(k-1) < 2$ pour tout $k \ge 4$, l'invariant exact **$d = e_k - e_{k-1} \in \{0, 1\}$** tient sans exception. Chaque pas se réduit à 3 opérations sans branchement :
1. Alignement : $a_{\text{al}} = m_{k-1} \gg d$ (`d ∈ {0, 1}`).
2. Addition $W$-bit : $s = m_k + a_{\text{al}}$ avec retenue 1-bit $c \in \{0, 1\}$.
3. Normalisation : si $c = 1$, $m_{k+1} = (s \gg 1) \mid 2^{W-1}$ et $e_{k+1} = e_k + 1$ ; sinon $m_{k+1} = s$ et $e_{k+1} = e_k$.

#### Théorème de propagation d'erreur relative (vérifié par simulation)
Posons $\widehat{F}(k) = F(k)(1 + \varepsilon_k)$ et notons $\delta_{k+1}$ l'erreur d'arrondi locale d'un pas ($|\delta_{k+1}| \le u_{\text{step}}$, avec $u_{\text{step}} = 1{,}5 \cdot 2^{-(W-1)}$ en troncature et $0{,}5 \cdot 2^{-(W-1)} = 2^{-W}$ en arrondi au plus proche pair RNE). En divisant $\widehat{F}(k+1) = (\widehat{F}(k) + \widehat{F}(k-1))(1 + \delta_{k+1})$ par $F(k+1) = F(k) + F(k-1)$ :
$$\varepsilon_{k+1} = \bigl(\alpha_k \varepsilon_k + (1 - \alpha_k)\varepsilon_{k-1}\bigr)(1 + \delta_{k+1}) + \delta_{k+1}, \qquad \alpha_k = \frac{F(k)}{F(k+1)} \to \varphi^{-1} \approx 0{,}618034$$
C'est une **combinaison convexe** ($\alpha_k > 0$, $1 - \alpha_k > 0$) dont la matrice de transition a pour valeurs propres $\lambda_1 = 1$ (accumulation linéaire) et $\lambda_2 = -\varphi^{-2} \approx -0{,}382$ (mode oscillant amorti). Pour un biais constant $\delta$, la dérive stationnaire vérifie $c(2 - \varphi^{-1}) = 1$, soit un gain exact :
$$c = \frac{1}{1 + \varphi^{-2}} = \frac{\varphi}{\sqrt{5}} \approx 0{,}7236068 \qquad \Longrightarrow \qquad |\varepsilon_L| \le |\varepsilon_0| + \frac{\varphi}{\sqrt{5}}\, L \cdot u_{\text{step}} + O(L u_{\text{step}}^2)$$
**Vérification numérique exacte** (script Python contre `int` exact à partir de $k_0 = 10\,000$ sur $L = 10\,000$ pas) **[MESURÉ]** :
- `W = 128` troncature : dérive finale `-1 622,73 ULPs` (linéaire négative, strictement sous la borne déterministe `10 854,1 ULPs`).
- `W = 128` RNE : dérive finale `-11,12 ULPs`, max `24,22 ULPs` (marche aléatoire $O(\sqrt{L})$, strictement sous la borne déterministe `3 618,0 ULPs`).
- `W = 192` troncature / RNE : `-1 600,43 ULPs` / `-3,51 ULPs` (max `10,50 ULPs`), confirmant l'indépendance en $W$.

#### Ancrage périodique `BigFloat<4>` (256 bits) en $O(\log N)$ — et piège de l'amplification
Plutôt que d'exécuter un Fast Doubling exact multi-gigaoctets pour amorcer chaque segment de longueur $L_{\text{anchor}}$, chaque thread calcule son ancre $(F(k_0), F(k_0+1))$ en **Fast Doubling flottant `BigFloat<W_a>`** en $O(\log N)$ (`<= 37` itérations, `< 1 µs`, `32 o` de RAM).
Toutefois, chaque élévation au carré double l'erreur relative existante ($\frac{d\ln F(k)}{d\ln\varphi} \approx k$). Après le préfixe `uint64` (`k <= 80`, exact jusqu'à `k <= 93` où `bitlen(F(93)) = 64`), les premiers doublements dans `BigFloat<4>` restent **exacts sans aucun arrondi** tant que la paire $(F(k), F(k+1))$ tient dans `256` bits, soit jusqu'à `k <= 369` (`bitlen(F(368)) = 255`, `bitlen(F(369)) = bitlen(F(370)) = 256`, `9` bits de poids fort de $k_0$). Il reste donc au plus $d = \lceil \log_2(10^{11} / 369) \rceil = 29$ doublements effectivement soumis à l'arrondi en `BigFloat<4>`, amplifiant l'erreur locale d'un facteur $\le 3 \cdot 2^{29} < 2^{31}$ (**`27`–`31` bits perdus à `100B`**).

Vérification directe par script contre Binet 200 chiffres décimaux **[MESURÉ]** :

| Indice $N$ | `BigFloat<2>` (`128` bits) : bits exacts survivants | `BigFloat<3>` (`192` bits) : bits exacts survivants | **`BigFloat<4>` (`256` bits) : bits exacts survivants** |
|---:|---:|---:|---:|
| `1M` | `116,4` (`-11,6`) | `181,7` (`-10,3`) | `245,5` (`-10,5`) |
| `1B` | `108,9` (`-19,1`) | `172,6` (`-19,4`) | **`237,4`** (`-18,6`) |
| `10B` | `103,4` (`-24,6`) | `167,5` (`-24,5`) | **`234,8`** (`-21,2`) |
| `50B` | `101,0` (`-27,0`) | `166,0` (`-26,0`) | **`230,0`** (`-26,0`) |
| **`100B`** | **`100,0`** (insuffisant pour `P=34`!) | `165,0` (`-27,0`) | **`229,0`** (borne certifiée `>= 225` bits) |

Le kernel CUDA `dev_bf256_fib_pair` a été vérifié bit-à-bit contre Binet 200 chiffres sur les 64 bits de poids fort et l'exposant :
- `N = 1B` : `exp2 = 694241912`, `m[3] = 0xb1405c16c65f076e` — **`PASS` [MESURÉ]** ;
- `N = 100B` : `exp2 = 69424191361`, `m[3] = 0xeefbbaf47fde38f0` — **`PASS` [MESURÉ]**.

#### Intervalle d'ancrage $L_{\text{anchor}}$ et Dilemme du Fabricant de Tables (TMD) à `precision <= 34`
La précision maximale du contrat monorepo (`SCI_MAX_PRECISION = 34` dans [`fibc.hpp`](../../FibGPU/engines/cuda/include/fibc.hpp)) représente $\log_2(10^{34}) = \mathbf{112{,}95\text{ bits}}$. Pour garantir **0 dérive d'arrondi décimal** (arrondi exact *half-to-even* identique à la valeur exacte sur tous les $10^{11}$ termes), l'intervalle d'incertitude $[x_k(1 - |\varepsilon_L|), x_k(1 + |\varepsilon_L|)]$ ne doit pas franchir un demi-point décimal $(q + \frac{1}{2}) 10^{e-33}$ :

- **Pourquoi `u128` seul ne suffit pas sans départage à `precision = 34`** : `u128` ne laisse que $128 - 112{,}95 = 15{,}05$ bits de garde *même à $L = 0$*. Sur $N = 10^{11} \approx 2^{36{,}54}$ termes, par équirépartition, environ $2 \cdot 10^{11} \cdot 2^{-15{,}05} \approx \mathbf{5{,}9\text{ millions}}$ de termes tombent à moins de $2^{-128}$ d'un demi-point 34 chiffres (et avec $L_{\text{anchor}} = 2\,048$ en RNE, $|\varepsilon_L| \le 2^{-117{,}47}$, laissant `4,52` bits de garde, ce qui déclenche un départage bilatéral sur **`~8,7 %`** des termes — `~12 %` pour une marge tronquée à `4` bits). En revanche, pour **`precision <= 18`** (couvrant `P = 7` par défaut et `double` `P = 17`, soit `59,80` bits), `u128` avec **$L_{\text{anchor}} = 2^{20}$** (`1 048 576`) en RNE conserve `48,67` bits de garde (probabilité bilatérale TMD sur `100B` termes $2 N \cdot 2^{-48,67} = 4{,}46 \times 10^{-4} < \mathbf{4{,}5 \times 10^{-4}}$ ; et en troncature à $L_{\text{anchor}} = 2^{18}$, `49,09` bits → $3{,}34 \times 10^{-4} < 3{,}5 \times 10^{-4}$, $< 10^{-14}$ à `P = 7`), avec garde d'intervalle `O(1)` (`try_sci_window` de `fibc.hpp`).
- **Solution exacte pour `precision <= 34` sans dérive sur `100B` : promotion `u192` (`uint64 m[3], exp2 u64` = `32` octets alignés) + ancrage `BigFloat<4>` + garde d'intervalle** :
  - Marge brute : $192 - 112{,}95 = 79{,}05$ bits de garde.
  - En **troncature branchless** ($u_{\text{step}} = 1{,}5 \cdot 2^{-191}$) avec **$L_{\text{anchor}} = 2^{18} = 262\,144$** :
    $$|\varepsilon_L| \le 2^{-192} + 0{,}7236 \cdot 2^{18} \cdot 1{,}5 \cdot 2^{-191} = 2{,}85 \times 10^5 \cdot 2^{-191} < 2^{-172{,}8}$$
    Il reste **`59,8` bits de garde certifiés** au-delà de `precision = 34` !
  - En **RNE** ($u_{\text{step}} = 2^{-192}$) avec **$L_{\text{anchor}} = 2^{20} = 1\,048\,576$** :
    $$|\varepsilon_L| \le 2^{-192} + 0{,}7236 \cdot 2^{20} \cdot 2^{-192} < 2^{-172{,}4}$$
    Il reste **`59,5` bits de garde certifiés** !
  - **Garantie déterministe 0 dérive** : la probabilité qu'un seul terme parmi `100B` ($2^{36{,}54}$) tombe dans la fenêtre d'ambiguïté $2 \cdot 2^{-59{,}5}$ vaut $2^{36{,}54 - 58{,}5} \approx \mathbf{2{,}5 \times 10^{-7}}$ (`0` cas attendu sur tout `0..100B`). Si le test d'intervalle `[m_k - E_max, m_k + E_max]` détecte tout de même un chevauchement de demi-point décimal, il invoque un départage ponctuel `BigFloat<8>` (`512` bits, `~480` bits exacts à `100B`), offrant une **garantie mathématique déterministe de 0 dérive d'arrondi** pour un coût amorti nul.
  - **Coût mesuré de `u192` vs `u128`** : nul sur CPU 24T (`6,59` vs `6,34 Gterms/s`), et seulement `1,44×` sur RTX 5080 (`208,5` vs `299,8 Gterms/s`, soit `479,7 ms` pour `0..100B`!).

### 4.2 `mod-stream` : résidus `u64`, premier de Mersenne et CRT multi-premiers

Le mode `mod-stream` émet ou réduit $F(k) \bmod M$ sur `0..N` :
- **$\bmod 2^{64}$ (`low64`)** : addition native sans réduction, période de Pisano $\pi(2^{64}) = 3 \cdot 2^{63}$, compatible avec l'oracle `low64` de `FibPolyglotte`.
- **$\bmod (10^9 + 7)$ (`uint32`)** : compatible avec l'oracle `tests/` / `FibPolyglotte`. En AVX2, comme $a + b < 2^{31}$, l'addition modulaire s'exécute en 2 instructions sans branchement : `_mm256_min_epu32(s, _mm256_sub_epi32(s, vmod))` (`8` flux parallèles par registre `YMM`, `16` par thread × `24` threads = `384` flux simultanés).
- **$\bmod (2^{61} - 1)$ (premier de Mersenne 61 bits)** : réduction exacte sans division `(s & P61) + (s >> 61)`, permettant un modulo premier 64 bits quasi natif sur CPU AVX2 et GPU.
- **Multi-premiers CRT (`2×32b` : `10^9+7, 998244353`, extensible $k$ premiers)** : produit simultané de plusieurs résidus indépendants dans un même parcours (empaquetés dans un seul `uint64_t` pour `2×32b`), utile pour l'audit probabiliste ou l'identification de périodes / divisibilités.

### 4.3 Micro-benchmarks réels GPU RTX 5080 (`sm_120`) vs CPU 24 threads AVX2 (`1B..100B`)

Deux architectures GPU ont été compilées (`nvcc 13.0 -O3 -arch=sm_120`, RTX 5080 Laptop `60 SMs`, `48,0 Mio` L2, `16 303 Mio` GDDR7) et confrontées au code CPU 24 threads OpenMP+AVX2 (`gcc 13.3.0 -O3 -march=native -fopenmp`) :
1. **`Warp-Coalesced Matrix Leapfrog Q^32`** : chaque warp de 32 lanes s'amorce en $O(\log N)$ sur $(F(\text{base}+l), F(\text{base}+l+1))$ puis avance en bloc de `+32` via la matrice constante $Q^{32}$ ($F_{31}=1\,346\,269$, $F_{32}=2\,178\,309$, $F_{33}=3\,524\,578$). À chaque itération, les 32 lanes portent 32 termes **strictement consécutifs** → écriture globale 100 % coalescée (`256 o`/warp) sans shared memory.
2. **`Block-Partitioned Fast-Doubling + Additive`** : chaque thread (`262 144` threads sur `1 024 × 256`) s'amorce en $O(\log N)$ sur son segment contigu et exécute la récurrence additive simple (1 addition/terme au lieu de 4 multiplications + 2 additions). Pour une sortie mémoire coalescée, une variante ajoute une transposition en shared memory `32×33` (`33,8 Kio` pour 4 warps/bloc).

#### Validation croisée bit-à-bit CPU 24T AVX2 $\equiv$ GPU RTX 5080 **[MESURÉ]**

Tous les noyaux ci-dessous produisent des digests XOR **rigoureusement identiques bit-à-bit** entre référence scalaire (`1M`), CPU 24T AVX2, GPU `Leapfrog Q^32` et GPU `BlockAdd` jusqu'à **`100B` termes** :

| Mode | Digest XOR `1B` | Digest XOR `10B` | Digest XOR `100B` | Statut croisé |
|---|---|---|---|---|
| `mod 2^64` | `15b6935fc1c88f3a` | `0bfd420866d64f3a` | `f327a08072428f3a` | **PASS** (CPU AVX2 = GPU Leapfrog = GPU BlockAdd) |
| `mod 10^9+7` | `0125a231` | `2af27f15` | `1f0617b2` | **PASS** (CPU AVX2 = GPU Leapfrog = GPU BlockAdd = CRT hi32) |
| `mod 2^61-1` | `12e64ecc3ec39e30` | `09b8d53c1bf8639c` | `0e4e2964e3787066` | **PASS** (CPU AVX2 = GPU BlockAdd à 1B/10B) |
| `sci-stream` (`m_hi ^ exp2`) | `2beabac10b9fb235` | `42acfbc7bbab3db7` | `652af0a0b07a2e2e` | **PASS** (CPU u128 = CPU u192 = GPU u128 = GPU u192) |

#### Débits et temps en calcul pur (`-format none` / XOR-digest) **[MESURÉ]**

| Moteur & variante | `1B` (temps / débit) | `10B` (temps / débit) | `50B` (temps / débit) | `100B` (temps / débit) |
|---|---:|---:|---:|---:|
| **GPU `BlockAdd` (`mod 2^64`)** | `0,41 ms` (`2 465,7 G/s`) | `3,51 ms` (`2 847,3 G/s`) | `18,13 ms` (`2 758,6 G/s`) | **`36,43 ms`** (**`2 744,8 G/s`**) |
| **GPU `BlockAdd` (`mod 10^9+7`)** | `0,49 ms` (`2 021,9 G/s`) | `4,45 ms` (`2 249,5 G/s`) | `22,16 ms` (`2 256,1 G/s`) | **`45,36 ms`** (**`2 204,4 G/s`**) |
| **GPU `BlockAdd` (`mod 2^61-1`)** | `1,04 ms` (`959,4 G/s`) | `9,56 ms` (`1 045,5 G/s`) | `48,19 ms` (`1 037,5 G/s`) | **`97,89 ms`** (**`1 021,5 G/s`**) |
| **GPU `BlockAdd` (CRT `2×32`)** | `1,09 ms` (`913,7 G/s`) | `10,53 ms` (`950,0 G/s`) | `51,15 ms` (`977,5 G/s`) | **`101,55 ms`** (**`984,8 G/s`**) |
| **GPU `Leapfrog Q^32` (`mod 2^64`)** | `1,37 ms` (`728,2 G/s`) | `13,93 ms` (`718,0 G/s`) | `69,05 ms` (`724,1 G/s`) | **`156,57 ms`** (**`638,7 G/s`**) |
| **GPU `Leapfrog Q^32` (`mod 10^9+7`)** | `3,65 ms` (`273,6 G/s`) | `37,18 ms` (`269,0 G/s`) | `183,49 ms` (`272,5 G/s`) | **`375,66 ms`** (**`266,2 G/s`**) |
| **GPU `sci-stream u128` + `BF256`** | `3,95 ms` (`253,3 G/s`) | `32,12 ms` (`311,4 G/s`) | `161,15 ms` (`310,3 G/s`) | **`333,54 ms`** (**`299,8 G/s`**) |
| **GPU `sci-stream u192` + `BF256`** | `5,53 ms` (`180,9 G/s`) | `48,08 ms` (`208,0 G/s`) | `267,18 ms` (`187,1 G/s`) | **`479,73 ms`** (**`208,5 G/s`**) |
| **CPU 24T AVX2 (`mod 2^64`)** | `9,96 ms` (`100,4 G/s`) | `35,03 ms` (`285,5 G/s`) | `~155 ms` **[PROJETÉ]** | **`310,34 ms`** (**`322,2 G/s`**) |
| **CPU 24T AVX2 (`mod 10^9+7`)** | `8,36 ms` (`119,6 G/s`) | `36,41 ms` (`274,7 G/s`) | `~157 ms` **[PROJETÉ]** | **`314,66 ms`** (**`317,8 G/s`**) |
| **CPU 24T AVX2 (`mod 2^61-1`)** | `11,16 ms` (`89,6 G/s`) | `106,69 ms` (`93,7 G/s`) | `~533 ms` **[PROJETÉ]** | `~1,07 s` **[PROJETÉ]** |
| **CPU 24T `sci-stream u128` + `BF256`** | `153,49 ms` (`6,52 G/s`) | `1 577,9 ms` (`6,34 G/s`) | `~7,89 s` **[PROJETÉ]** | `~15,8 s` **[PROJETÉ]** |
| **CPU 24T `sci-stream u192` + `BF256`** | `160,75 ms` (`6,22 G/s`) | `1 517,1 ms` (`6,59 G/s`) | `~7,59 s` **[PROJETÉ]** | `~15,2 s` **[PROJETÉ]** |

*(Unité `G/s` = milliards de termes par seconde `Gterms/s`. En `sci-stream`, `L_anchor` est plafonné à `262 144` sur les paliers `100B` GPU et tous les paliers CPU.)*

#### Impact de la coalescence mémoire VRAM (`1B × uint64 = 8,00 Go` GDDR7) **[MESURÉ]**

| Noyau CUDA d'écriture VRAM (`8,00 Go`) | Temps | Débit termes | Bande passante GDDR7 | Shared memory |
|---|---:|---:|---:|---:|
| `BlockAdd` (écriture non coalescée) | `79,83 ms` | `12,53 Gterms/s` | `100,2 Go/s` | `0 o` |
| **`Warp-Coalesced Leapfrog Q^32`** | **`9,66 ms`** | **`103,54 Gterms/s`** | **`828,3 Go/s`** | **`0 o`** |
| `BlockAdd` + transposition smem `32×33` | `9,73 ms` | `102,77 Gterms/s` | `822,2 Go/s` | `33,8 Kio`/bloc |

**Arbitrage GPU clair** :
- En **calcul pur / réduction / filtrage in-GPU** (`-format none`, digest, comptage de prédicats), **`BlockAdd`** domine de **`3,8×` à `8,3×`** (`2 745 Gterms/s` vs `639 Gterms/s` en `mod 2^64`).
- Dès qu'on **matérialise le flux en VRAM / DMA PCIe**, **`Warp-Coalesced Matrix Leapfrog Q^32`** sature intégralement la GDDR7 (`828,3 Go/s`, `8,26×` devant `BlockAdd` naïf) sans consommer le moindre octet de shared memory ; pour `sci-stream` (où le saut $Q^{32}$ en virgule flottante coûterait plus cher que la transposition), **`BlockAdd` + transposition smem `32×33`** atteint la même saturation GDDR7 (`822,2 Go/s`).

### 4.4 Bilan calcul pur vs streaming E/S NVMe / `zstd` (`1B`, `10B`, `50B`, `100B`)

#### Sondes E/S et compression réelles sur cet hôte (WSL2 `/dev/sdd` ext4 sur NVMe, `zstd 1.5.6`) **[MESURÉ]**

| Sonde E/S / `zstd` | Charge testée | Temps | Débit mesuré | Ratio / taille par terme |
|---|---|---:|---:|---:|
| Écriture séquentielle `O_DIRECT + fsync` | `512 Mio` | `0,251 s` | **`2 141,1 Mo/s`** (`2 041,9 Mio/s`) | `1,00×` |
| Écriture séquentielle tamponnée + `fsync` | `512 Mio` | `0,453 s` | `1 184,9 Mo/s` (`1 130,0 Mio/s`) | `1,00×` |
| `zstd -1 -T0` sur `sci-ASCII P=7` (unique) | `168,0 Mo` (`8M` termes, `21 o/t`) | `0,069 s` | **`2 445,9 Mo/s`** (`116,47 Mterms/s`) | **`3,40×`** (`6,18 o/terme`, sortie `720 Mo/s`) |
| `zstd --fast=3 -T0` sur `sci-ASCII P=7` | `168,0 Mo` (`8M` termes) | `0,067 s` | `2 496,7 Mo/s` (`118,89 Mterms/s`) | `2,14×` (`9,80 o/terme`, sortie `1 165 Mo/s`) |
| `zstd -1 -T0` sur `sci-ASCII P=34` (unique) | `196,0 Mo` (`4M` termes, `49 o/t`) | `0,080 s` | `2 465,3 Mo/s` (`50,31 Mterms/s`) | **`2,68×`** (`18,27 o/terme`, sortie `919 Mo/s`) |
| `zstd -1 -T0` sur `mod-stream u64` (Fibonacci réel) | `128,0 Mo` (`16M` termes, `8 o/t`) | `0,074 s` | `1 723,5 Mo/s` (`215,44 Mterms/s`) | **`1,0000×`** (incompressible, `8,00 o/t`) |

#### Comparaison finale : calcul pur vs export NVMe / `zstd` (`1B` à `100B`)

*(Colonne calcul pur : **[MESURÉ]** ; colonnes E/S NVMe / `zstd` : **[PROJETÉ]** depuis les sondes ci-dessus — `2,141 Go/s` NVMe `O_DIRECT` et `116,47 Mterms/s` `zstd -1 -T0`.)*

| Palier $N$ | Calcul pur GPU `mod 2^64` **[MESURÉ]** | Calcul pur GPU `sci u192` **[MESURÉ]** | Calcul pur CPU 24T `mod 2^64` **[MESURÉ]** | Export `mod-u64` brut NVMe (`8 o/t`) **[PROJETÉ]** | Export `sci-ASCII P=7` + `zstd -1 -T0` (`6,18 o/t`) **[PROJETÉ]** | Export `sci-bin` compact (`8,125 o/t`\* / `16,125 o/t`\*\*) NVMe **[PROJETÉ]** |
|---|---:|---:|---:|---:|---:|---:|
| **`1B`** | `0,41 ms` | `5,53 ms` | `9,96 ms` | `8,0 Go` (`3,7 s`) | `6,2 Go` (`8,6 s`) | `8,1 Go` (`3,8 s`) / `16,1 Go` (`7,5 s`) |
| **`10B`** | `3,51 ms` | `48,08 ms` | `35,03 ms` | `80,0 Go` (`37,4 s`) | `61,8 Go` (`85,9 s`) | `81,3 Go` (`37,9 s`) / `161,3 Go` (`75,3 s`) |
| **`50B`** | `18,13 ms` | `267,18 ms` | `~155 ms` **[PROJETÉ]** | `400,0 Go` (`186,8 s`) | **`309,0 Go`** (`429,3 s`) | `406,3 Go` (`189,7 s`) / `806,3 Go` (`376,6 s`) |
| **`100B`** | **`36,43 ms`** | **`479,73 ms`** | **`310,34 ms`** | `800,0 Go` (`373,6 s`†) | `618,0 Go` (`858,6 s`†) | `812,5 Go` (`379,5 s`†) / `1,61 To` (`753,1 s`†) |

*\*Format binaire compact `sci-bin` : comme $F(k+1)/F(k) \to \varphi < 10$, l'exposant **décimal** satisfait aussi $e_{10}(k+1) - e_{10}(k) \in \{0, 1\}$ (`1` seul bit/terme, `64×` plus compact qu'un `uint64`) ; en sérialisant la **mantisse décimale déjà arrondie** issue du moteur `u192` + `BigFloat<8>` ($q_k < 10^{18} < 2^{64}$ en `u64` pour `P <= 18` → `8,125 o/terme`, ou $q_k < 10^{34} < 2^{128}$ en `u128` pour `P <= 34` → `16,125 o/terme`), on élimine tout double arrondi (zéro collision TMD). Une variante purement binaire `(mantisse binaire u64/u128, delta_exp2 1 bit)` évite la conversion décimale avec une erreur binaire `<= 0,5 ULP`, mais sans garantie de ré-arrondi décimal exact à `P = 18` ou `34`.*
*†À `100B`, le stockage persistant brut ou compressé (`618 Go`–`1,61 To`) dépasse l'espace libre mesuré sur `C:` (`553,6 Go` / `515,6 Gio`, cf. [`01-infrastructure-et-baselines.md`](01-infrastructure-et-baselines.md)) : le mode par défaut à `100B` doit être la **réduction / filtrage / hachage in-GPU** (`-format none` / digest), l'export complet vers disque ou pipe `stdout` restant un opt-in explicite avec garde-fou d'espace disque.*

---

## 5. Synthèse des recommandations pour `FibCPUGPU` (`C5`)

> **Statut historique (étude phase 1)** : les recommandations ci-dessous synthétisent les micro-benchmarks bruts de phase 1 (antérieurs aux PoC-5/6). Pour les contrats normatifs définitifs — socle unifié C++20 (`GM-SYS-01`), sous-commandes CLI `range`/`stride`/`stream --format digest` (`GM-SYS-04`), moteur décimal-prêt `Q64.64`/`Q116.76` à $L_{\text{anchor}} = 65\,536$ (`GM-STREAM-02`) et autorisation `--zstd` sur `"FIBC"` v1 `.fibc.zst` (`GM-STREAM-10`) — faire foi exclusivement à [`06-poc-streaming-sci-et-formats.md`](06-poc-streaming-sci-et-formats.md) et à [`docs/adr/0001-architecture.md`](../docs/adr/0001-architecture.md).

1. **Verrouiller le garde-fou $\Theta(N^2)$ dès le CLI** : refuser immédiatement (code de sortie `4`, avant toute allocation) toute demande de liste exacte `-format bin` dont le volume $\sum_{k=A}^B 8 L(k)$ dépasse le budget disque/RAM explicite, et orienter automatiquement l'utilisateur vers le Mode 1 (sous-plage `[A..B]`), le Mode 2 (`--stride Δ`) ou le Mode 3 (`--stream sci|mod`).
2. **Mode 1 (`[A..B]` exact)** : implanter `L1-Tiled Limb-Stripe Addition` en C17 ou Rust AVX2 (`S = 1 024` limbes = `16 Kio`/paire, `K = 256` termes, `uint8_t carries[256]`) sous orchestrateur Go, avec émission `sci` `O(1)` directement sur la dernière tranche (`4 024 termes/s` à `1B` sur 24 cœurs) et anneau de double tamponnage ordonné pour `"FIBC"` v1.
3. **Mode 2 (checkpoints stridés)** : aiguiller dynamiquement selon $\Delta$ entre `L1-Tiled` (`Δ <= 12`), $Q^\Delta$ à 3 produits asymétriques (`13 <= Δ < Δ*_2` avec $L_\Delta^* = 0{,}5\,L_n^{0{,}8}$) et Fast Doublings parallèles / `Milestone DAG` (`Δ >= Δ*_2` ou `M < 4P`).
4. **Mode 3 (`0..100B` en $O(1)$)** :
   - Sur **RTX 5080 (défaut local `0 CU`)** : `BlockAdd` pour le calcul pur / réduction (`36 ms` `mod 2^64`, `480 ms` `sci u192` à `100B`), `Warp-Coalesced Matrix Leapfrog Q^32` pour l'export VRAM/DMA `mod-stream` (`828 Go/s` GDDR7, `0` shared memory), et `BlockAdd + smem 32×33` pour l'export `sci-stream`.
   - Sur **CPU seul (repli portable)** : boucles OpenMP/Rust 24 threads AVX2 (`322 Gterms/s` `mod 2^64`, `6,5 Gterms/s` `sci u192`), donnant `0..100B` en `0,31 s` (`mod`) et `~15,2 s` (`sci u192`).
   - **Exactitude `sci-stream` certifiée** : ancrage `BigFloat<4>` (256 bits, `~229` bits exacts à `100B`), mantisse `u128` ($L_{\text{anchor}} = 2^{20}$) pour `precision <= 18`, promotion automatique en **`u192`** ($L_{\text{anchor}} = 2^{18}$ troncature / $2^{20}$ RNE) + garde d'intervalle + départage `BigFloat<8>` (512 bits) pour `19 <= precision <= 34`, garantissant **0 dérive d'arrondi sur `100B` termes**.
   - **Zéro `zstd` sur flux binaires entropiques** : réserver `zstd -1 -T0` au texte `sci-ASCII` (`3,40×` à `P=7`, `2,68×` à `P=34`), jamais à `mod-stream` ni aux limbes `"FIBC"` v1 (`1,0000×`).

# Dossier 08 — Audit des algorithmes `FibCPU` et Preuve de Concept `PoC-8` (`GM-FIBCPU-01` à `GM-FIBCPU-06`)

Document technique et empirique · `0 CU` local · Évalue de façon exhaustive la pertinence d'exploiter les algorithmes, optimisations et patrons d'ingénierie de [`FibCPU/`](../../FibCPU/README.md) au sein de [`FibCPUGPU/`](../README.md) (`C3 + C4 + C5`), puis tranche **6 décisions normatives closes (`GM-FIBCPU-01` à `GM-FIBCPU-06`)** intégrées dans [`docs/adr/0001-architecture.md`](../docs/adr/0001-architecture.md).

> **Discipline épistémique stricte (`IA-R1`, `IA-R3`)** : **`[MESURÉ]`** = mesure directe sur l'hôte de référence (`FibCPU/fibcalc.exe`, `FibGPU/build/fibgpu`) ; **`[MESURÉ PoC]`** = mesure directe du prototype C++20 `PoC-8B` compilé et exécuté en WSL2 ; **`[VÉRIFIÉ]`** = audit direct du code source ligne à ligne ou parité bit-à-bit contre `GMP` (`mpz_fib2_ui`, `mpn_mul_n`, `mpn_sqr`) ; **`[PROJETÉ]`** = extrapolation analytique explicitement ancrée sur les mesures physiques de l'hôte. Unités SI (`Ko`, `Mo`, `Go`) et IEC (`Kio`, `Mio`, `Gio`) strictement distinguées.

## Synthèse exécutive

L'audit complet du code source de `FibCPU/` (`A1`–`A5`) et la campagne empirique **`PoC-8`** (`FibCPU` `fast`/`matrix`/`fft` + `FibGPU` `cpu-flint`/`cuda-ntt` + prototype C++20 `Schoolbook → Karatsuba → Toom-3 → NTT 3×64b` validé bit-à-bit contre `GMP`) établissent cinq conclusions directes :

1. **Non à la délégation boîte noire à `FibCPU` et non au portage de `bigfft` (anneaux de Fermat)** : `FibCPU` plafonne à `74,00 Gio` (`50B`) / `146,74 Gio` (`100B`) avec `largeWordPools` capé à `4,00 Gio`, ne fournit pas `F(n-1)` en mode rapide (incompatible `PROOF_ITEM` v3 / Cassini), ajoute `+12,6 ms` de surcoût de processus à `10M`, et dupliquerait ~`4 500` lignes d'anneaux de Fermat incompatibles avec les noyaux CUDA 3×64 bits. `FibCPU` demeure **strictement un oracle externe boîte noire** (`verify --parity`, `tests/`).
2. **Oui à la chaîne adaptative C++20 `Schoolbook → Karatsuba → Toom-3 → NTT 4-step 3×64b` (`GM-FIBCPU-03`)** : les seuils exacts mesurés sur `Core Ultra 9 275HX` sont **`32`/`48` limbes** (`SB→KA`), **`384`/`512` limbes** (`KA→T3`, gain **`+9,3 %`** à `F(1M)` et **`+7,6 %`** à `F(10M)` `[MESURÉ PoC]`) et **`8 192` limbes (`512 Kibits` / `524 288` bits)** (`T3→NTT 24T`). À `100K` et `1M`, `fibcpugpu-cpu` C++20 bat déjà `FibCPU` (`0,096` vs `0,248 ms` ; `2,339` vs `3,408 ms` `[MESURÉ PoC]`).
3. **Recalibration du seuil `--engine auto` (`CPU → CUDA`) de `10M` à `100M` (`GM-FIBCPU-03`)** : l'initialisation réelle du contexte CUDA en WSL2 coûte `150–188 ms` calcul (`203–255 ms` mur `[MESURÉ]`), si bien que `fibcpugpu-cpu` C++20 bat `cuda-ntt` de **`5,4×` à `584×` en calcul** (**`7,3×` à `964×`** face au temps mur CUDA) sur `100K..10M` et ne croise le GPU qu'à **`N = 100M`** (`241 ms` vs `255 ms` mur `[MESURÉ PoC]`).
4. **Deux pépites `FibCPU` à fort levier immédiat à adapter en C++20 (`GM-FIBCPU-02`, `GM-FIBCPU-04`)** :
   - **`parallelSteal`** (vol de travail atomique lock-free sur topologie hybride `8P+16E`) : **`+16,28 %` à `+32,33 %`** mesurés en ABBA face au découpage statique (`+20,99 %` à `F(100M)` `[MESURÉ PoC]`).
   - **`TransformCache` `REV-14` + `isFibSymMatrix` (`3` produits)** : **`+22,53 %` à `+24,88 %`** mesurés sur `stride` $Q^\Delta$ (`10` sauts, `27 hits / 3 misses`, `0` allocation de clé `[MESURÉ PoC]`).
5. **Rejet normatif du raccourci final `i == 0` à 1 produit sur chemin certifié (`GM-FIBCPU-01`)** : il supprime `F(n-1)` (exigé par `PROOF_ITEM` v3 et Cassini), **ralentit `F(1M)` de `+10,9 %`** (car `a² ‖ c²` s'exécutent en parallèle sur 2 P-cores `[MESURÉ PoC]`) et ne gagne que `12,4–16,9 %` en NTT CPU pure (et rien sur l'architecture GPU `5,09 s` qui exige `F(n-1)`).

---

## 1. Audit exhaustif du code source de `FibCPU/` (`A1`–`A5`, `[VÉRIFIÉ]`)

Tous les fichiers cités ci-dessous ont été inspectés directement dans `FibCPU/` en lecture seule (aucune modification du monorepo).

### 1.1 `A1` — Fast Doubling Takahashi, préfixe `uint64` et bit final `i == 0`

- **Sources vérifiées** : [`fastdoubling.go`](../../FibCPU/internal/fibonacci/fastdoubling.go#L17-L614), [`doubling_framework.go`](../../FibCPU/internal/fibonacci/doubling_framework.go#L64-L579), [`constants.go`](../../FibCPU/internal/fibonacci/constants.go#L29-L154).
- **Mécanismes clés identifiés** :
  1. **Préfixe `uint64` sans allocation** ([`advanceUint64Prefix`](../../FibCPU/internal/fibonacci/doubling_framework.go#L236-L264)) : évalue directement les bits de poids fort tant que l'indice courant reste **`<= 92`** à l'intérieur de la boucle (pour conserver $F(k+1) \le F(93) < 2^{64}$) ou **`<= 93`** au tout dernier bit sans jamais calculer $F(94) > 2^{64}-1$. Cohérent avec le piège `F(93)`/`F(94)` de `GM-EXACT-07`.
  2. **Combinaison Takahashi fusionnée en 1 passe** ([`takahashiCombineOdd`](../../FibCPU/internal/fibonacci/doubling_framework.go#L358-L391), [`takahashiCombineEven`](../../FibCPU/internal/fibonacci/doubling_framework.go#L393-L425), [`takahashiCombine`](../../FibCPU/internal/fibonacci/doubling_framework.go#L427-L439)) : remplace 5 passes `math/big` par une unique passe sur les limbes (`3,25×` moins de trafic mémoire DDR5) exploitant `a = F(k)`, `c = F(k-1)` et les deux carrés $S_a = a^2$, $S_c = c^2$ (adopté via ADR-0015 D2 pour `-15,93 %` à `-24,03 %` en multi-cœur) ; complété par [`addTwoInPlace`](../../FibCPU/internal/fibonacci/doubling_framework.go#L272-L297) et [`subTwoInPlace`](../../FibCPU/internal/fibonacci/doubling_framework.go#L299-L323) en $O(1)$ amorti pour le terme $\pm 2(-1)^k$.
  3. **Cache d'état `stateCache` hors-GC et détachement *zero-copy*** ([`FastDoublingCalculator`](../../FibCPU/internal/fibonacci/fastdoubling.go#L97-L115), [`detachedResult`](../../FibCPU/internal/fibonacci/fastdoubling.go#L271-L287), [`prepareStateForN`](../../FibCPU/internal/fibonacci/fastdoubling.go#L366-L408), [`clearStateAliases`](../../FibCPU/internal/fibonacci/fastdoubling.go#L476-L546), [`finalizeStateReleaseTo`](../../FibCPU/internal/fibonacci/fastdoubling.go#L554-L614)) : réutilise les tampons d'état jusqu'à `maxCachedArenaWords = 4 000 000` (`32,0 Mo` SI / `30,52 Mio` IEC), plafond pool `maxArenaPoolWords = 50 000 000` (`400,0 Mo` SI / `381,47 Mio` IEC), et retourne le slice final sans copie.
  4. **Parallélisme externe `a² ‖ c²`** ([`executeParallel2`](../../FibCPU/internal/fibonacci/doubling_framework.go#L64-L92), [`shouldParallelizeMultiplicationCached`](../../FibCPU/internal/fibonacci/fastdoubling.go#L198-L232), [`constants.go`](../../FibCPU/internal/fibonacci/constants.go#L47-L118)) : lance `op1` dans une goroutine et exécute `op2` *inline* entre `DefaultParallelThreshold = 16 384` bits (`32 768` bits si `numCPU > 16`, cf. `A5`) et `ParallelFFTMaxBits = 4 000 000` bits (`~62 500` limbes), au-delà duquel la parallélisation est exclusivement intra-transformée pour éviter le doublement RAM.
- **Analyse mathématique critique du raccourci final `i == 0` à 1 produit** ([`executeTakahashiFinalStepMultiplications`](../../FibCPU/internal/fibonacci/doubling_framework.go#L485-L513) et [`executeTakahashiFinalStepFFT`](../../FibCPU/internal/fibonacci/fft.go#L468-L495)) :
  - Pour le dernier bit $i = 0$ de $n$ (avec $k = \lfloor n/2 \rfloor$, $a = F(k)$, $c = F(k-1)$, $\varepsilon = (-1)^k$) :
    - **$n = 2k$ (pair)** : $F(2k) = a \cdot (a + 2c)$ (`1` produit de deux facteurs distincts, soit `3` transformées NTT au lieu de `4` pour deux carrés $a^2, c^2$, `-25 %` sur le dernier pas).
    - **$n = 2k+1$ (impair)** : $F(2k+1) = (2a - c)(2a + c) + 2\varepsilon$ (`1` produit, `3` transformées au lieu de `4`).
  - **Incompatibilité structurelle avec `FibCPUGPU`** : ces deux formules **ne produisent pas $F(n-1)$**. Or `FibCPUGPU` impose :
    1. **`PROOF_ITEM` v3 (`GM-EXACT-09`)** : `fnm1_mod_p[0..7]` réduit depuis le tampon réel $F(n-1)$ et identité de Cassini $F(n-1)^2 + F(n)F(n-1) - F(n)^2 = (-1)^n$ obligatoires. Sans $F(n-1)$, aucune preuve de paire ni Cassini n'est vérifiable (sauf à payer un second produit pour reconstruire $F(n-1)$, annulant tout le gain).
    2. **`Milestone DAG` (`C4`) & `CalculatePair` (`range`/`stride`)** : chaque nœud interne `1B → 5B → 10B → 50B` a besoin de la paire complète $(F(k), L(k))$ ; seul le tout dernier jalon feuille `100B` pourrait y prétendre, où il briserait `PROOF_ITEM` v3.
    3. **Effet pervers à `1M` prouvé par `PoC-8B`** : dans la zone Toom-3 (`< 8 192` limbes), les 2 carrés $a^2 \parallel c^2$ s'exécutent en parallèle sur 2 P-cores, tandis que le produit unique $a(a+2c)$ est mono-threadé et **ralentit `F(1M)` de `+10,9 %`** (§ 2.5).

### 1.2 `A2` — Exponentiation matricielle, symétrie `FibSym`, Strassen et `localFFTCache`

- **Sources vérifiées** : [`matrix.go`](../../FibCPU/internal/fibonacci/matrix.go#L47-L82), [`matrix_framework.go`](../../FibCPU/internal/fibonacci/matrix_framework.go#L50-L259), [`matrix_ops.go`](../../FibCPU/internal/fibonacci/matrix_ops.go#L75-L798).
- **Mécanismes clés identifiés** :
  - **Exponentiation matricielle complète** (`ExecuteMatrixLoop`, `squareFibPower` posant `knownFibDet = -1` au premier pas puis `+1` [`L136-L151`](../../FibCPU/internal/fibonacci/matrix_framework.go#L136-L151), `squareFibPowerMatrix` [`L707-L735`](../../FibCPU/internal/fibonacci/matrix_ops.go#L707-L735) réduisant le carré à `2` carrés $b^2, d^2$, `multiplyFinalMatrixEntry` [`L216-L259`](../../FibCPU/internal/fibonacci/matrix_framework.go#L216-L259) à `2` produits) : malgré ces réductions, chaque bit `1` exige une multiplication matricielle complète et les mesures `PoC-8A` confirment un ralentissement systématique de **`1,94×` à `3,35×`** face à `FastDoubling` sur `100K..200M` (§ 2.2).
  - **Strassen-Winograd** ([`multiplyMatrixStrassen`](../../FibCPU/internal/fibonacci/matrix_ops.go#L387-L442)) : ramène 7 produits à 6 en exploitant $S_2 = F(r) + F(r-1) - F(r+1) = 0$, mais reste strictement dominé par `isFibSymMatrix` (`3` produits) dès que les deux matrices sont des puissances de $Q$.
  - **Pépite 1 — Multiplication symétrique Fibonacci `3` produits** ([`isFibSymMatrix`](../../FibCPU/internal/fibonacci/matrix_ops.go#L311-L317), [`multiplyMatrixFibSymmetric`](../../FibCPU/internal/fibonacci/matrix_ops.go#L328-L350)) : pour deux matrices puissances de $Q$ vérifiant $b = c$ et $a - d = b$, trois produits suffisent :
    $$p_1 = a_1 a_2, \qquad p_2 = b_1 b_2, \qquad p_3 = d_1 d_2 \;\Longrightarrow\; C_{11} = p_1 + p_2, \quad C_{22} = p_2 + p_3, \quad C_{12} = C_{11} - C_{22}$$
    Dans `FibCPUGPU`, ce schéma s'applique directement au saut matriciel **`stride` $Q^\Delta$ multi-limbes (`Δ >= 93`)** : les `3` facteurs fixes $(a_2, b_2, d_2) = (F(\Delta+1), F(\Delta), F(\Delta-1))$ ne sont transformés qu'**une seule fois** par bloc et réutilisés à chaque pas via `TransformCache` (§ 2.6).
  - **Pépite 2 — Déduplication fréquentielle intra-opération `localFFTCache`** ([`localFFTCache`](../../FibCPU/internal/fibonacci/matrix_ops.go#L83-L122), [`executeMatrixFFTProducts`](../../FibCPU/internal/fibonacci/matrix_ops.go#L270-L292)) : table fixe de `14` entrées indexées par pointeur de tampon qui évite de re-transformer un même opérande dans une opération multi-produits. Directement transposable dans `Tripling` ($\widehat{P_3}$ partagé entre $F(k)\cdot P_3$ et $L(k)\cdot P_3$) et `Quintupling` ($P_{\text{hi}}$-partagé) du `Milestone DAG`.

### 1.3 `A3` — Schönhage-Strassen récursif (`bigfft`), `AdaptiveStrategy`, `FFTBasedCalculator` et `-tags gmp`

- **Sources vérifiées** : [`strategy.go`](../../FibCPU/internal/fibonacci/strategy.go#L93-L239), [`fft.go`](../../FibCPU/internal/fibonacci/fft.go#L84-L495), [`fft_based.go`](../../FibCPU/internal/fibonacci/fft_based.go#L26-L85), [`bigfft/fft.go`](../../FibCPU/internal/bigfft/fft.go#L44-L367), [`bigfft/fft_core.go`](../../FibCPU/internal/bigfft/fft_core.go#L32-L117), [`bigfft/fermat.go`](../../FibCPU/internal/bigfft/fermat.go#L38-L1135), [`calculator_gmp.go`](../../FibCPU/internal/fibonacci/calculator_gmp.go#L15-L267).
- **Constats vérifiés** :
  - **`bigfft` (Schönhage-Strassen sur anneaux de Fermat $\mathbb{Z}/(2^{nW}+1)\mathbb{Z}$)** : bascule de `math/big` à FFT à `defaultFFTThresholdWords = 1 800` limbes (`115 200` bits, [`bigfft/fft.go:50`](../../FibCPU/internal/bigfft/fft.go#L50), ou `DefaultFFTThreshold = 220 000` bits côté `fibonacci`), table `fftSizeThreshold` jusqu'à `k = 16` (`900 << 20` bits [`L276-L280`](../../FibCPU/internal/bigfft/fft.go#L276-L280)), et surtout **FFT négacyclique récursive hébergée dans le `BumpAllocator`** dès `defaultFermatRecursiveFFTThreshold = 1 152` mots ([`fermat.go:47`](../../FibCPU/internal/bigfft/fermat.go#L47), [`fermatNegacyclicMulInBump`](../../FibCPU/internal/bigfft/fermat.go#L833-L916), `fourierNegacyclicInner` [`L766-L778`](../../FibCPU/internal/bigfft/fermat.go#L766-L778), `divByPow2` [`L171-L193`](../../FibCPU/internal/bigfft/fermat.go#L171-L193), `addVWInPlace` [`L84-L107`](../../FibCPU/internal/bigfft/fermat.go#L84-L107)) qui évite les multiplications modulaires (papillons par décalages/additions purs) avec `0 alloc/op`.
  - **Limites rédhibitoires pour `FibCPUGPU` (`50B`–`100B`)** :
    1. **OOM structurel** : les polynômes de Fermat gonflent la mémoire de travail à **`74,00 Gio` (`50B`)** et **`146,74 Gio` (`100B`)** (Dossier 02 § 3.1), contre `28,80 Gio` (`"ram"`) / `20,72 Gio` (`"spill-odirect"`) en NTT séquentielle 3×64 bits.
    2. **Coût de duplication** : porter `bigfft` (~`4 500` lignes Go) en C++20 créerait un second moteur arithmétique entièrement disjoint de `cuda-3p64` pour une fenêtre étroite (`10M..100M`) où `fibcpugpu-cuda` prend de toute façon le relais dès `100M` sur hôte GPU.
  - **`FFTBasedCalculator`** ([`fft_based.go:26-85`](../../FibCPU/internal/fibonacci/fft_based.go#L26-L85)) : force `FFTOnlyStrategy` dès le premier bit ; son propre commentaire indique qu'il est plus lent que `FastDoubling` à `1M` et `10M`, et `PoC-8A` prouve qu'il reste **`1,02×` à `4,48×` plus lent sur toute la plage `100K..200M`** (§ 2.2).
  - **`calculator_gmp.go` (`//go:build gmp`)** ([`calculator_gmp.go:15-267`](../../FibCPU/internal/fibonacci/calculator_gmp.go#L15-L267)) : dépend de `github.com/ncw/gmp` (viole `ZeroThirdPartyDeps` + CGO + licence LGPL/GPL) et subit la copie sérialisée `g.Bytes()` / `SetBytes` ([`L64, L189, L204`](../../FibCPU/internal/fibonacci/calculator_gmp.go#L64)). Strictement à écarter en production (GMP reste un oracle externe de test C++ uniquement).

### 1.4 `A4` — Parallélisme hybride `8P+16E` (`parallelSteal`) et `TransformCache` (`REV-14`)

- **Précision factuelle importante (`[VÉRIFIÉ]`)** : contrairement à l'intuition d'un placement dans `fft_core.go`, le mécanisme `parallelSteal` réside dans **[`FibCPU/internal/bigfft/fft_recursion.go#L154-L244`](../../FibCPU/internal/bigfft/fft_recursion.go#L154-L244)** et irrigue **`9` boucles chaudes** : [`executeReconstruction`](../../FibCPU/internal/bigfft/fft_recursion.go#L497-L539) (`L510`) et `8` boucles de [`fft_poly.go`](../../FibCPU/internal/bigfft/fft_poly.go#L281-L1425) (`L281, L582, L774, L944, L1070, L1201, L1370, L1425`).
- **Mécanique de `parallelSteal`** ([`fft_recursion.go:154-244`](../../FibCPU/internal/bigfft/fft_recursion.go#L154-L244)) :
  - `computeStealBlock` (`L169-L189`) dimensionne un bloc dynamique $\approx \max(1, \text{total} / (4 \cdot \text{workers}))$ borné pour amortir l'atomique `atomic.Int64.Add(block)` tout en offrant `4×` sur-partitionnement.
  - Sur CPU hybride Intel `8P+16E`, les P-cores consomment naturellement davantage de blocs sans jamais attendre un E-core lent en fin de barrière — exactement le problème de *tail latency* observé en PoC-1 sur le wavefront rigide (`3 243` vs `4 036 t/s`).
  - Complété par `minDeepParallelWords = 4 096` (`L96`), `maxParallelFFTDepth = max(3, ceil(log2(GOMAXPROCS)))` (`L86-L107`), la feuille radix-4 `fourierBase2` (`L250-L268`) et `fourierSequential` (`L283-L320`).
- **Mécanique de `TransformCache` (`REV-14`)** ([`FibCPU/internal/bigfft/fft_cache.go#L46-L488`](../../FibCPU/internal/bigfft/fft_cache.go#L46-L488)) :
  - Cache LRU thread-safe (`DefaultTransformCacheConfig` : `MaxEntries = 256`, `MinBitLen = 100 000`, cap mémoire `FFTCacheMaxBytesCap = 512 << 20` [`constants.go:154`](../../FibCPU/internal/fibonacci/constants.go#L154)).
  - **Clé 64 bits `REV-14` à séparation de domaine et `0 alloc/op`** ([`cacheKeyDomainNat = 0`](../../FibCPU/internal/bigfft/fft_cache.go#L218), [`cacheKeyBuilder`](../../FibCPU/internal/bigfft/fft_cache.go#L224-L287)) : hache `(domain, k, n, m, len(x), limbs)` via `maphash` sans allouer de chaîne ni de slice, et effectue la copie du tampon transformé **hors du verrou d'écriture** ([`L440-L481`](../../FibCPU/internal/bigfft/fft_cache.go#L440-L481)).
  - **Observation critique** : dans `FibCPU`, `FastDoubling` contourne `TransformCache` (qui n'a aucun hit en Fast Doubling car les opérandes changent à chaque bit, [`fft_core.go:61-66`](../../FibCPU/internal/bigfft/fft_core.go#L61-L66)) ; seuls `matrix` et `calibration` l'utilisent. Dans `FibCPUGPU`, son point d'application exact à fort rendement est **`stride` $Q^\Delta$** (où les `3` transformées de $Q^\Delta$ sont réutilisées $M$ fois de suite, **`+22,5–24,9 %` mesurés en `PoC-8B`**) et le partage intra-pas `Tripling`/`Quintupling`.

### 1.5 `A5` — Mémoire, calibration ABBA, `sciFloat`, `"FIBC"` v1 et `list.go`

- **Arène & `BumpAllocator` scopé** :
  - [`ArenaSizingForN`](../../FibCPU/internal/fibonacci/memory/arena.go#L43-L58) pré-dimensionne `5` tampons de `wordsNeeded/2 + wordsNeeded/32 + 512 ≈ 2,66× wordsNeeded` dans un seul bloc contigu ([`CalculationArena`](../../FibCPU/internal/fibonacci/memory/arena.go#L75-L170)).
  - [`BumpAllocator`](../../FibCPU/internal/bigfft/bump.go#L47-L461) offre un marquage scopé `save()` (`L157`) / `restore(bumpMark)` (`L166`) à coût $O(1)$ et `EstimateTransformBumpCapacity` (`L422-L461`), `bumpMaxPooledWords = 16M` (`L49`).
  - [`pool.go`](../../FibCPU/internal/bigfft/pool.go#L20-L129) combine `wordSlicePools` (puissances de 4 jusqu'à `16M` mots) et `largeWordPools` (paliers quart d'octave `(16M, 512M]` mots, `<= 25 %` perte, capés à **`4,00 Gio`**) + `ReserveLargeWordCap` (`L92`). En C++20 sans GC, `BumpAllocator` scopé et le pré-dimensionnement d'arène s'adaptent directement en `std::vector<uint64_t>` pré-alloué, tandis que `largeWordPools` et [`GCController`](../../FibCPU/internal/fibonacci/memory/gc_control.go#L72-L308) (`GOMEMLIMIT` + `runtime/metrics`) sont spécifiques au GC Go et sans objet.
- **Calibration ABBA & plancher `>16` cœurs** :
  - [`calibration.go`](../../FibCPU/internal/calibration/calibration.go#L28-L472) : `CalibrationN = 10M` (`L28`), **`calibrationPassTrials = 3`** tours entrelacés aller-retour **ABBA** ([`runInterleavedTrials`](../../FibCPU/internal/calibration/calibration.go#L263-L305)) pour neutraliser la dérive thermique/turbo, escalade `AutoCalibrateWithProfile` (`FastStrategy → CompleteStrategy` [`L422-L472`](../../FibCPU/internal/calibration/calibration.go#L422-L472)).
  - [`microbench.go`](../../FibCPU/internal/calibration/microbench.go#L29-L425) : 7 itérations, budget `400 ms`, score de confiance **`stability × decisiveness`** (`L343-L390`).
  - [`profile.go`](../../FibCPU/internal/calibration/profile.go#L45-L266) : profil JSON versionné (`CurrentProfileVersion = 5`, expiration 7 jours, validation signature matérielle, écriture par renommage atomique avec *retry* Windows).
  - [`config/thresholds.go`](../../FibCPU/internal/config/thresholds.go#L85-L94) : chaîne de résolution à 5 niveaux et **plancher automatique `32 768` bits (`512` limbes) dès `numCPU > 16`** — règle directement confirmée par `PoC-8B` (§ 2.5 : descendre à `128` limbes ralentit `F(100K)` de **`2,21×`** sur 24 cœurs).
- **`sciFloat`, `"FIBC"` v1 et `list.go`** :
  - [`bigfft/scientific.go`](../../FibCPU/internal/bigfft/scientific.go#L64-L733) : **précision factuelle** — les symboles réels sont `sciFloat` (`L64`), `FormatScientific` (`L184`), `AppendScientificWords` (`L204`), `appendSciFast` (`L377`), `appendSciExactBinary` (`L530`), `extractTop128` (`L590`) et `buildTop128Interval` (`L617`) (et non `formatScientific128Top`). Utilise un encadrement par intervalle dirigé 384 bits (zéro `float64`, zéro base 10) avec repli binaire exact. Côté C++20, `FibCPUGPU` dispose déjà de l'équivalent streaming `Q64.64`/`Q116.76` + `BF512` (`GM-STREAM-02`) ; côté Go (`internal/fibc` / `internal/oracle`), `FormatScientific` par encadrement 128/384 bits est directement réutilisable en stdlib `0-dep` pour formater `sci` à partir des limbes `"FIBC"` v1.
  - [`fibc/format.go`](../../FibCPU/internal/fibc/format.go#L156-L313) : format canonique `"FIBC"` v1 (`24 + 8L`), `StreamWriter` `0-alloc`/trame (`L156-L196`), `validateTopLimb` (`L268-L280`), `assertEOF` (`L293-L313`) — déjà adopté (`GM-STREAM-04`).
  - [`list.go`](../../FibCPU/internal/fibonacci/list.go#L20-L307) : `CalculatePair` (`L29-L105`), `opportunisticAddMaxDelta = 64` (`L23`, déjà aligné sur `MaxAddDelta = 64` de `GM-EXACT-07`), mais `ComputeRange` (`L123-L185`) reste mono-thread et est surclassé par `L1-Tiled` 24T (`4 024 t/s` `[MESURÉ]`).

---

## 2. Preuve de Concept empirique `PoC-8` (`0 CU`, bit-à-bit validé contre `GMP`)

### 2.1 Protocole et environnement

- **Hôte** : `Intel Core Ultra 9 275HX` (`24` cœurs `8P+16E`, AVX2/BMI2/ADX, sans AVX-512), `63,38 Gio` DDR5 hôte (`31,03 Gio` WSL2), `NVIDIA GeForce RTX 5080 Laptop GPU` (`sm_120`, `15,92 Gio` GDDR7, CUDA `13.0`), `0 CU`.
- **`PoC-8A` (baselines existantes)** : `FibCPU/fibcalc.exe` (Go `1.27.4`, `-machine -d -format sci`, `1` warmup + médiane de `3` sur `100K..200M`, `1` passe à `1B`) et `FibGPU/build/fibgpu` en WSL (`--no-fibcpu --quiet --json`, `cpu-flint` FLINT `3.6.0` AVX2/FMA et `cuda-ntt` RTX 5080, médiane de `3` sur `100K..200M`, `1` passe à `1B`).
- **`PoC-8B` (prototype C++20 `0-dep` dans `/tmp/fibcpugpu_poc_fibcpu_*`, nettoyé après exécution)** : compilé par `g++ 13.3.0 -std=c++20 -O3 -march=haswell -mavx2 -mbmi2 -madx -pthread` (conformément à `GM-SYS-01`/`GM-COLAB-02`), lié à `-lgmp` uniquement comme oracle de test. Implémente :
  - `Schoolbook` (`__uint128_t`), `Karatsuba`, `Toom-3` (évaluation/interpolation exacte Bodrato-Zanoni `0, ±1, +2, ∞`), `NTT 4-step 3×64b` (triplets $p_1, p_2, p_3$ de `GM-EXACT-01`, radix `{2, 3, 5}`, Garner 192 bits), `parallelSteal` atomique lock-free (`std::atomic<size_t>::fetch_add`), boucle Takahashi complète (`2-sqr PROOF` et `1-mul` final), et `TransformCache` LRU `REV-14` (clé 64 bits `splitmix64` à séparation de domaine, `0 alloc` clé) sur `stride` $Q^\Delta$ (`isFibSymMatrix` 3 produits).
- **Oracle `GMP` (`[VÉRIFIÉ]`)** : **`ALL PASS` (0 écart bit-à-bit)** sur `Schoolbook`, `Karatsuba`, `Toom-3` (tailles paires/impaires + limbes saturés `0xffffffffffffffff`), `NTT 3×64b` (radix `1/3/5`, saturés + aléatoires, `parallelSteal` + `static`), `Takahashi` (`2-sqr` et `1-mul` de `100K` à `200M` + `bitlen(1B) = 694 241 913`), et `TransformCache` `stride` ×10 (`2M/Δ=100K` et `20M/Δ=1M`).

### 2.2 `PoC-8A` — Baselines réelles `FibCPU` vs `FibGPU` (`100K` à `1B`, `[MESURÉ]`)

| $N$ | Limbes `u64` | `FibCPU fast` (`calc` / `wall`) | `FibCPU matrix` (`calc` / `wall`) | `FibCPU fft` (`calc` / `wall`) | `FibGPU cpu-flint` (`comp` / `wall`) | `FibGPU cuda-ntt` (`comp` / `wall`) | Ratio `matrix`/`fast` |
|---:|---:|---:|---:|---:|---:|---:|---:|
| **`100K`** | `1 085` | **`0,248`** / `11,14 ms` | `0,480` / `10,37 ms` | `1,111` / `11,12 ms` | `1,88` / `9,84 ms` | `56,02` / `92,53 ms` | `1,94×` |
| **`1M`** | `10 848` | **`3,408`** / `14,83 ms` | `7,404` / `18,77 ms` | `4,256` / `15,14 ms` | **`1,26`** / `6,66 ms` | `158,82` / `209,21 ms` | `2,17×` |
| **`10M`** | `108 476` | `19,321` / `31,90 ms` | `41,118` / `55,37 ms` | `19,710` / `32,67 ms` | **`6,41`** / `13,32 ms` | `150,87` / `202,86 ms` | `2,13×` |
| **`50M`** | `542 377` | — | — | — | **`24,25`** / `36,74 ms` | `154,96` / `213,22 ms` | — |
| **`100M`** | `1 084 753` | `92,672` / `111,37 ms` | `309,985` / `345,41 ms` | `100,765` / `120,17 ms` | **`54,79`** / `93,56 ms` | `187,67` / `254,76 ms` | **`3,35×`** |
| **`200M`** | `2 169 506` | `196,508` / `223,51 ms` | `591,473` / `649,89 ms` | `207,469` / `234,35 ms` | **`104,24`** / `154,52 ms` | `174,61` / `245,84 ms` | `3,01×` |
| **`1B`** | `10 847 530` | `908` / `973,7 ms` | — | — | `511,73` / `654,48 ms` | **`227,29`** / **`311,36 ms`** | — |

**Enseignements clés `PoC-8A`** :
- `FibCPU fast` bat `matrix` (`1,94×–3,35×`) **et** `fft` (`1,02×–4,48×`) à chaque taille.
- Sous WSL2, l'initialisation du contexte CUDA + lancement noyau pèse **`~150–175 ms` calcul (`~203–255 ms` mur)** : jusqu'à `100M` inclus, le CPU domine nettement le GPU en temps mur.

### 2.3 `PoC-8B` Exp 1 & 1b — Seuils exacts `Schoolbook → Karatsuba → Toom-3 → NTT 3×64b` (`[MESURÉ PoC]`)

Médiane de `5` exécutions en microsecondes (`µs`), `g++ 13.3 -O3 -march=haswell -mavx2 -mbmi2 -madx -pthread`, `24` threads pour `NTT24` :

| Limbes $L$ | Bits (IEC) | `SB_sqr` | `KA_sqr` | `T3_sqr` | `NTT1T_sq` | `NTT24_sq` | `SB_mul` | `KA_mul` | `T3_mul` | `NTT1T_mu` | `NTT24_mu` | Vainqueur (`sqr` / `mul`) |
|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---|
| `16` | `1 Ki` | `0,1` | `0,1` | — | — | — | `0,1` | `0,1` | — | — | — | `SB` / `SB` |
| `32` | `2 Ki` | `0,3` | `0,3` | — | — | — | `0,4` | **`0,4`** | — | — | — | `SB` / **`SB→KA`** |
| `48` | `3 Ki` | `0,6` | **`0,5`** | — | — | — | `1,1` | **`0,9`** | — | — | — | **`SB→KA`** / `KA` |
| `64` | `4 Ki` | `1,0` | `1,0` | — | — | — | `2,0` | **`1,4`** | — | — | — | `KA` / `KA` |
| `128` | `8 Ki` | `4,0` | **`3,2`** | — | — | — | `7,7` | **`4,4`** | — | — | — | `KA` / `KA` |
| `256` | `16 Ki` | `14,4` | `9,4` | `9,4` | — | — | `28,3` | `13,3` | `13,4` | — | — | `KA` / `KA` |
| `384` | `24 Ki` | `32,1` | `17,5` | `18,5` | — | — | `63,9` | `26,4` | **`25,0`** | — | — | `KA` / **`KA→T3`** |
| `512` | `32 Ki` | `62,8` | `32,7` | **`27,4`** | `328,7` | `852,2` | `112,5` | `40,5` | **`39,1`** | `458,8` | `1 339,1` | **`KA→T3`** (`-16 %`) / `T3` |
| `1 024` | `64 Ki` | — | `98,2` | **`80,2`** | `764,1` | `1 147,7` | — | `125,6` | **`113,9`** | `1 024,5` | `1 695,1` | `T3` (`-18 %`) / `T3` |
| `2 048` | `128 Ki` | — | `306,7` | **`247,1`** | `1 529,2` | `1 413,3` | — | `400,8` | **`333,3`** | `2 132,4` | `2 181,2` | `T3` (`-19 %`) / `T3` |
| `4 096` | `256 Ki` | — | `848,0` | **`687,0`** | `3 158,9` | `1 920,0` | — | `1 186,1` | **`928,8`** | `4 439,3` | `2 713,6` | `T3` (`-19 %`) / `T3` |
| `6 144` | `384 Ki` | — | `1 579,7` | **`1 297,5`** | `5 342,9` | `2 047,7` | — | `2 322,0` | **`1 833,4`** | `7 595,2` | `3 369,9` | `T3` (`-18 %`) / `T3` |
| `8 192` | `512 Ki` | — | `2 709,0` | **`2 086,0`** | `6 772,8` | `2 186,3` | — | `3 837,3` | **`2 702,9`** | `9 502,8` | `3 981,6` | `T3` (`-23 %`) / `T3` |
| `16 384` | `1 Mi` | — | `8 142,4` | `5 605,0` | `14 483,8` | **`2 985,6`** | — | `11 134,6` | `7 997,5` | `20 619,7` | **`4 921,5`** | `NTT24` (`1,88×`) / `NTT24` |
| `32 768` | `2 Mi` | — | — | `16 713,9` | `30 800,1` | **`5 206,9`** | — | — | `21 403,2` | `42 887,1` | **`5 955,4`** | `NTT24` (`3,21×`) / `NTT24` |

**Balayage fin `Exp 1b` (`Toom-3` vs `NTT-24T`, `µs`, médiane de `5`, `[MESURÉ PoC]`)** :

| Limbes $L$ | Bits (IEC) | `T3_sqr` | `NTT24_sqr` | `T3_mul` | `NTT24_mul` | Verdict |
|---:|---:|---:|---:|---:|---:|---|
| `6 144` | `384 Ki` | **`1 249,5`** | `2 985,8` | **`1 749,5`** | `3 079,3` | `Toom-3` net (`1,8–2,4×`) |
| `7 680` | `480 Ki` | **`1 823,6`** | `2 328,2` | **`2 652,5`** | `3 540,6` | `Toom-3` (`1,28–1,33×`) |
| **`8 192`** | **`512 Ki`** | **`2 168,7`** | `2 255,9` | **`2 937,4`** | `2 948,6` | **Point d'équilibre exact** (`±2 %`, sur passe 1 : `1 862` vs `2 032`) |
| **`9 216`** | **`576 Ki`** | `2 534,0` | **`2 238,1`** | `3 146,0` | **`3 042,1`** | **`NTT24` gagne `sqr` ET `mul`** |
| `10 240` | `640 Ki` | `2 959,3` | **`2 441,0`** | `4 121,2` | **`3 572,9`** | `NTT24` (`+13–18 %`) |
| `12 288` | `768 Ki` | `3 603,1` | **`2 312,4`** | `4 732,6` | **`3 158,6`** | `NTT24` (`+33–36 %`) |
| `16 384` | `1 Mi` | `5 863,9` | **`2 645,7`** | `8 061,5` | **`3 667,0`** | `NTT24` (**`2,20×`**) |

**Seuils normatifs retenus pour `fibcpugpu-cpu`** : `SB → KA` = **`32` limbes (`mul`) / `48` limbes (`sqr`)** ; `KA → Toom-3` = **`384` limbes (`mul`) / `512` limbes (`sqr`)** ; `Toom-3 → NTT 3×64b (24T)` = **`8 192` limbes (`512 Kibits` / `524 288` bits)** (carré) / **`8 192–9 216` limbes (`512–576 Kibits` / `524 288–589 824` bits)** (produit) ; en mono-thread (`--threads 1`), le seuil `Toom-3 → NTT-1T` se situe au-delà de `32 768` limbes (`2 Mibits` / `2 097 152` bits), ce que `fibcpugpu-cpu` ajuste automatiquement par facteur `threads == 1 ? 32768 : 8192`.

### 2.4 `PoC-8B` Exp 2 — ABBA `parallelSteal` vs découpage statique sur `8P+16E` (`[MESURÉ PoC]`)

Carré complet `NTT 4-step 3×64b` + Garner 192b + retenue sur `24` threads (`8P+16E`), protocole entrelacé **ABBA**, médiane de `5` :

| Limbes $L$ | Taille NTT $N$ | Équivalent Fibonacci | `parallelSteal` | `static` chunking | Gain mesuré |
|---:|---:|---|---:|---:|---:|
| `65 536` | `131 072` | `~6M` | **`5,983 ms`** | `7,796 ms` | **`+23,26 %`** |
| `131 072` | `262 144` | `~12M` | **`9,705 ms`** | `14,341 ms` | **`+32,33 %`** |
| `262 144` | `524 288` | `~24M` | **`18,871 ms`** | `25,476 ms` | **`+25,93 %`** |
| `524 288` | `1 048 576` | `~48M` | **`38,556 ms`** | `46,052 ms` | **`+16,28 %`** |
| `1 084 753` | `2 621 440` | **`F(100M)`** | **`105,771 ms`** | `133,877 ms` | **`+20,99 %`** |

**Conclusion Exp 2** : le vol de travail dynamique `parallelSteal` issu de `FibCPU` élimine le goulot de fin de barrière des 16 E-cores et offre un gain soutenu de **`+16,3 %` à `+32,3 %`** sans aucun coût mémoire.

### 2.5 `PoC-8B` Exp 3 — Takahashi C++20 complet `100K..1B` & recalibrations (`[MESURÉ PoC]`)

| $N$ | Limbes | `C++20 2-sqr PROOF` | `noToom3` (`T3 gain`) | `C++20 1-mul` (`vs 2-sqr`) | `FibCPU fast` (`calc` / `wall`) | `cpu-flint` (`comp` / `wall`) | `cuda-ntt` (`comp` / `wall`) | Oracle `GMP` |
|---:|---:|---:|---:|---:|---:|---:|---:|---|
| **`100K`** *(par `>=512`)* | `1 085` | **`0,096 ms`** | — | `0,077 ms` (`-19,5 %`) | `0,248` / `11,14 ms` | `1,88` / `9,84 ms` | `56,02` / `92,53 ms` | **`PASS`** |
| **`100K`** *(par `>=128`)* | `1 085` | `0,212 ms` *(2,21× pire!)* | `0,205` (`-3,3 %`) | `0,171 ms` (`-19,7 %`) | `0,248` / `11,14 ms` | `1,88` / `9,84 ms` | `56,02` / `92,53 ms` | **`PASS`** |
| **`1M`** | `10 848` | **`2,339 ms`** | `2,578` (**`+9,3 %`**) | `2,595 ms` (**`+10,9 %` pire!**) | `3,408` / `14,83 ms` | `1,26` / `6,66 ms` | `158,82` / `209,21 ms` | **`PASS`** |
| **`10M`** | `108 476` | `27,781 ms` | `30,072` (**`+7,6 %`**) | `24,336 ms` (`-12,4 %`) | `19,321` / `31,90 ms` | `6,41` / `13,32 ms` | `150,87` / `202,86 ms` | **`PASS`** |
| **`100M`** | `1 084 753` | `241,160 ms` | `233,658` (`-3,2 %` bruit) | `200,312 ms` (`-16,9 %`) | `92,672` / `111,37 ms` | `54,79` / `93,56 ms` | **`187,67`** / **`254,76 ms`** | **`PASS`** |
| **`200M`** | `2 169 506` | `514,374 ms` | `522,948` (`+1,6 %`) | `430,019 ms` (`-16,4 %`) | `196,508` / `223,51 ms` | `104,24` / `154,52 ms` | **`174,61`** / **`245,84 ms`** | **`PASS`** |
| **`1B`** *(1 passe)* | `10 847 530` | `3 238,1 ms` *(scalaire)* | — | — | `908` / `973,7 ms` | `511,73` / `654,48 ms` | **`227,29`** / **`311,36 ms`** | `bitlen` exact |

**Quatre constats quantitatifs décisifs** :
1. **Confirmation empirique du plancher `512` limbes (`32 768` bits) de `FibCPU`** : abaisser le seuil de parallélisme externe `a² ‖ c²` à `128` limbes réveille le pool de 24 threads trop tôt et **dégrade `F(100K)` de `2,21×`** (`0,096 → 0,212 ms`). Le fenêtrage normatif de `a² ‖ c²` dans `FibCPUGPU` est fixé à **`[512 limbes (32 Kibits / 32 768 bits), 8 192 limbes (512 Kibits / 524 288 bits))`** sur **`> 16` cœurs**, et **désactivé sur `<= 16` cœurs** (défaut conservateur `[PROJETÉ]` ; au-delà de `8 192` limbes, `NTT24` parallélise déjà tous les cœurs).
2. **Paradoxe `1-mul` à `1M` (`+10,9 %` plus lent)** : à `1M`, le dernier pas est encore sous Toom-3 (`5 424` limbes) ; le chemin `2-sqr` exécute $a^2 \parallel c^2$ simultanément sur 2 P-cores (`2,339 ms`), alors que le chemin `1-mul` sérialise $a(a+2c)$ sur 1 cœur (`2,595 ms`). Combiné à l'incompatibilité `PROOF_ITEM` v3 / Cassini, cela clôt définitivement le rejet du raccourci `1-mul` sur tout chemin certifié.
3. **Seuil réel `fibcpugpu-cpu → fibcpugpu-cuda` = `N = 100M` (`10^8`)** : `Dossier 04` § 4.1 (`GM-SYS-03`) fixait le seuil `--engine auto` à `10^7` en supposant `~80 ms` d'init CUDA. Les mesures réelles (`203–255 ms` mur `cuda-ntt` sous WSL2) démontrent que **`fibcpugpu-cpu` domine jusqu'à `N < 100M`** (`27,8 ms` vs `202,9 ms` à `10M`, soit **`7,3×` plus rapide**). Le seuil normatif `--engine auto` pour `calc`/`list` est relevé à **`N >= 100M`** (`10^8`, ajustable via `--calibrate` si présent ; `stream` conserve `>= 10^7` où le GPU est `2–10×` plus rapide dès `10M`).
4. **Recalibration honnête de la projection `C2` CPU-seul à `100B` (`IA-R3`, concordance `PoC-7` ↔ `PoC-8B`)** :
   - La projection `~82,5 s` ([`ANALYSE_SOLUTIONS_CANDIDATES.md`](../ANALYSE_SOLUTIONS_CANDIDATES.md) § 4.2) représente la **borne optimisée AVX2/radix-4-8** extrapolée depuis `cpu-flint` (`6,70 s` à `10B`, FFT flottante `AVX2/FMA` 4×FP64).
   - Le prototype scalaire `PoC-8B` (NTT radix-2/3/5 + division `%` dans Garner) mesure **`3,24 s` à `1B` `[MESURÉ PoC]`**, ce qui projette `~36 s` (`10B`), `~185 s` (`50B`) et **`~376 s` (`100B`)** `[PROJETÉ]` — en concordance exacte (`±1 %`) avec la borne brute scalaire locale de [`Dossier 07`](07-poc-colab-cpu-et-coexecution.md#L129-L150) (`1,270 G-bfly/s` local sur `472,3 G` papillons → `372 s + 4 s Garner = 376 s`, soit `1 107,7 s / 2,93 = 378 s` Colab).
   - Avec une NTT CPU production **radix-4 + Montgomery `c_128`-safe / Goldilocks + Garner sans `%`** (mêmes réductions que `PoC-3`, facteur `~2×` estimé sur CPU `[PROJETÉ]`), le repli CPU pur `C2` `0-dep` sans vectorisation AVX2 de la NTT s'établit à **`~1,5–1,8 s` (`1B`), `~16–20 s` (`10B`), `~85–110 s` (`50B`) et `~160–220 s` (`100B`)** `[PROJETÉ]` (encadré entre la borne optimisée AVX2 `~82,5 s` et la borne brute scalaire `~376 s`). Sur l'hôte cible avec RTX 5080, `C3` CUDA prend le relais dès `100M` (`8,38 s` à `100B`), et `C2` reste le repli autonome sans GPU qui franchit `50B`/`100B` dans `28,80 Gio` là où `FibCPU` (`146,74 Gio`) et `cpu-flint` (`84,86 Gio`) échouent en OOM.

### 2.6 `PoC-8B` Exp 4 — `TransformCache` (`REV-14`) sur `stride` $Q^\Delta$ ×10 (`[MESURÉ PoC]`)

Enchaînement de `10` sauts successifs $Q^{A + j\Delta} = Q^{A + (j-1)\Delta} \cdot Q^\Delta$ via **`isFibSymMatrix` (`3` produits NTT 3×64b)** avec cache LRU indexé par clé 64 bits `REV-14` (`0` allocation de clé, domaine séparé) pour les `3` transformées constantes de $Q^\Delta$ :

| Scénario `stride` (`10` sauts) | Taille NTT $N$ | Sans cache | Avec `TransformCache REV-14` | Gain mesuré | Hits / Misses | Oracle `GMP` |
|---|---:|---:|---:|---:|---:|---|
| `base = 2M`, `Δ = 100K` | `40 960` | `117,48 ms` | **`91,02 ms`** | **`+22,53 %`** | `27 / 3` | **`PASS`** |
| `base = 20M`, `Δ = 1M` | `393 216` | `683,29 ms` | **`513,28 ms`** | **`+24,88 %`** | `27 / 3` | **`PASS`** |

**Conclusion Exp 4** : sur un régime `stride` $Q^\Delta$ multi-limbes (`M >= 4`), `TransformCache` élimine les `3` transformées avant de $Q^\Delta$ sur les $M-1$ sauts suivants (`27/30` = `90 %` de hits à $M=10$, tendant vers `33 %` de transformées NTT économisées au total), livrant **`+22,5 %` à `+24,9 %`** de gain net mesuré avec un plafond mémoire strict `<= 512 Mio` (`FFTCacheMaxBytesCap`).

---

## 3. Matrice normative exhaustive (`REPRENDRE` / `ADAPTER` / `ÉCARTER`)

| Composant / algorithme `FibCPU/` | Source vérifiée | Verdict | Justification quantitative & technique | Cible dans `FibCPUGPU/` |
|---|---|---|---|---|
| **Préfixe `uint64` (`<= 92` int. / `<= 93` final)** | [`doubling_framework.go#L236-L264`](../../FibCPU/internal/fibonacci/doubling_framework.go#L236-L264) | **`REPRENDRE`** | Évite les 7 premiers pas multi-précision et le débordement `F(94) > 2^64-1` (`GM-EXACT-07`). | `engines/common/` + `internal/dag/` |
| **Combinaison Takahashi fusionnée 1 passe + `±2` $O(1)$** | [`doubling_framework.go#L272-L439`](../../FibCPU/internal/fibonacci/doubling_framework.go#L272-L439) | **`REPRENDRE`** | `3,25×` moins de trafic DDR5 vs passes séparées ; `addTwoInPlace`/`subTwoInPlace` $O(1)$. | `engines/common/` (`fibcpugpu-cpu`, `fibcpugpu-cuda`) |
| **Raccourci final `i == 0` à `1` produit** | [`doubling_framework.go#L485-L513`](../../FibCPU/internal/fibonacci/doubling_framework.go#L485-L513) | **`ÉCARTER`** | Omet `F(n-1)` → casse `PROOF_ITEM` v3 & Cassini ; ralentit `1M` de `+10,9 %` (`PoC-8B`). | Interdit sur tout chemin certifié |
| **Multiplication `isFibSymMatrix` (`3` produits)** | [`matrix_ops.go#L311-L350`](../../FibCPU/internal/fibonacci/matrix_ops.go#L311-L350) | **`ADAPTER`** | Optimal pour `stride` $Q^\Delta$ multi-limbes (`Δ >= 93`), combiné avec `TransformCache`. | `engines/cpu/` (`T05`) |
| **`localFFTCache` intra-opération (`14` slots)** | [`matrix_ops.go#L83-L122`](../../FibCPU/internal/fibonacci/matrix_ops.go#L83-L122) | **`ADAPTER`** | Partage $\widehat{P_3}$ (`Tripling`) et $\widehat{P_{\text{hi}}}$ (`Quintupling`) dans le `Milestone DAG`. | `engines/common/` (`T11`) |
| **Exponentiation matricielle & Strassen-Winograd** | [`matrix_framework.go#L50-L259`](../../FibCPU/internal/fibonacci/matrix_framework.go#L50-L259), [`matrix_ops.go#L387-L442`](../../FibCPU/internal/fibonacci/matrix_ops.go#L387-L442) | **`ÉCARTER`** | `1,94×`–`3,35×` plus lent que `FastDoubling` (`PoC-8A`) ; Strassen (6 prod.) dominé par `isFibSymMatrix` (3 prod.). | Non porté |
| **Délégation boîte noire à `FibCPU` (`< 100M`)** | `FibCPU/fibcalc` | **`ÉCARTER`** | Brise l'isolation autonome + `PROOF_ITEM` v3 (`F(n-1)` absent) ; surcoût `+12,6 ms` processus ; C++20 gagne déjà `100K..1M`. | Oracle externe seul (`verify --parity`, `tests/`) |
| **Portage `bigfft` (anneaux de Fermat récursifs)** | [`bigfft/fermat.go#L47-L916`](../../FibCPU/internal/bigfft/fermat.go#L47-L916) | **`ÉCARTER`** | OOM `74,00`/`146,74 Gio` à `50B`/`100B`, ~`4 500` lignes dupliquées disjointes de CUDA 3×64b. | Remplacé par `SB→KA→T3→NTT 3×64b` |
| **Stratégie adaptative multi-régimes CPU** | [`strategy.go#L93-L239`](../../FibCPU/internal/fibonacci/strategy.go#L93-L239), [`fft.go#L84-L140`](../../FibCPU/internal/fibonacci/fft.go#L84-L140) | **`ADAPTER`** | Adaptée en C++20 `0-dep` : `SB → KA (32/48) → Toom-3 (384/512, +7,6–9,3 %) → NTT 3×64b (8 192 limbes)` (`PoC-8B`). | `engines/common/mul_sub.hpp` (`T04`, `T09`) |
| **`FFTBasedCalculator` & `-tags gmp` (`ncw/gmp`)** | [`fft_based.go#L26-L85`](../../FibCPU/internal/fibonacci/fft_based.go#L26-L85), [`calculator_gmp.go#L15-L267`](../../FibCPU/internal/fibonacci/calculator_gmp.go#L15-L267) | **`ÉCARTER`** | `fft` `1,02×–4,48×` plus lent (`PoC-8A`) ; `ncw/gmp` viole `ZeroThirdPartyDeps` (CGO/LGPL + copie `SetBytes`). | Non porté (GMP = oracle de test C++ seul) |
| **Vol de travail atomique `parallelSteal` (`8P+16E`)** | [`fft_recursion.go#L154-L244`](../../FibCPU/internal/bigfft/fft_recursion.go#L154-L244), [`fft_poly.go#L281-L1425`](../../FibCPU/internal/bigfft/fft_poly.go#L281-L1425) | **`ADAPTER`** | **`+16,28 %` à `+32,33 %`** mesurés en ABBA (`PoC-8B` Exp 2, `+20,99 %` à `F(100M)`). | `engines/common/parallel_steal.hpp` (`T04`, `T09`) |
| **Plancher parallèle `32 768` bits (`>16` cœurs) & cap `4M` bits** | [`config/thresholds.go#L85-L94`](../../FibCPU/internal/config/thresholds.go#L85-L94), [`constants.go#L108-L118`](../../FibCPU/internal/fibonacci/constants.go#L108-L118) | **`ADAPTER`** | Évite la régression `2,21×` mesurée à `100K` (`128` vs `512` limbes) et le doublement RAM en NTT `> 4M` bits. | `engines/common/` (`T04`, `T09`) |
| **`TransformCache` LRU clé 64b `REV-14` (`<= 512 Mio`)** | [`fft_cache.go#L46-L488`](../../FibCPU/internal/bigfft/fft_cache.go#L46-L488) | **`ADAPTER`** | **`+22,53 %` à `+24,88 %`** sur `stride` $Q^\Delta$ (`PoC-8B` Exp 4, `0 alloc` clé, domaine séparé). | `engines/common/transform_cache.hpp` (`T05`) |
| **`BumpAllocator` `save/restore` & `CalculationArena` `2,66×`** | [`bump.go#L157-L173`](../../FibCPU/internal/bigfft/bump.go#L157-L173), [`arena.go#L43-L170`](../../FibCPU/internal/fibonacci/memory/arena.go#L43-L170) | **`ADAPTER`** | Pré-allocation contiguë + pile temporaire $O(1)$ en C++20 `std::vector` pour `KA`/`Toom-3`/`NTT` (`0` `malloc` en boucle). | `engines/common/` (`T04`, `T09`) |
| **`GCController` & `largeWordPools` (cap `4 Gio`)** | [`gc_control.go#L72-L308`](../../FibCPU/internal/fibonacci/memory/gc_control.go#L72-L308), [`pool.go#L41-L82`](../../FibCPU/internal/bigfft/pool.go#L41-L82) | **`ÉCARTER`** | Spécifiques au GC Go (`sync.Pool`) et plafonnés à `4 Gio` (incompatibles `50B`/`100B`). | Non porté (gestion explicite C++20) |
| **Calibration ABBA entrelacée (`3` tours, profil JSON atomique)** | [`calibration.go#L259-L472`](../../FibCPU/internal/calibration/calibration.go#L259-L472), [`microbench.go#L343-L390`](../../FibCPU/internal/calibration/microbench.go#L343-L390), [`profile.go#L45-L250`](../../FibCPU/internal/calibration/profile.go#L45-L250) | **`ADAPTER`** | Protocole ABBA + score `stability × decisiveness` dans `fibcpugpu bench` et drapeau optionnel `--calibrate` (sans 9e commande). | `internal/bench/` (`T13`) |
| **`FormatScientific` (`sciFloat` intervalle 384b)** | [`bigfft/scientific.go#L184-L617`](../../FibCPU/internal/bigfft/scientific.go#L184-L617) | **`REPRENDRE`** | Patron d'encadrement déjà adapté en C++20 (`GM-STREAM-02`) ; directement réutilisable en Go stdlib `0-dep` pour `verify`/`fibc`. | `internal/fibc/` / `internal/oracle/` (`T02`) |
| **Format `"FIBC"` v1 (`StreamWriter`, `validateTopLimb`, `assertEOF`)** | [`fibc/format.go#L156-L313`](../../FibCPU/internal/fibc/format.go#L156-L313) | **`REPRENDRE`** | Déjà normatif dans `FibCPUGPU` (`GM-STREAM-04`, `GM-EXACT-11`). | `internal/fibc/` (`T02`) |
| **`opportunisticAddMaxDelta = 64` & `ComputeRange`** | [`list.go#L23`](../../FibCPU/internal/fibonacci/list.go#L23), [`list.go#L123-L185`](../../FibCPU/internal/fibonacci/list.go#L123-L185) | **`REPRENDRE` / `ÉCARTER`** | Delta `64` déjà aligné (`GM-EXACT-07`) ; `ComputeRange` mono-thread écarté au profit de `L1-Tiled` 24T (`4 024 t/s`). | `internal/dag/` / `engines/cpu/` (`T04`, `T11`) |

---

## 4. Décisions normatives closes (`GM-FIBCPU-01` à `GM-FIBCPU-06`) et impact `ADR-0001`

Les six décisions ci-dessous sont **définitivement closes** (zéro option ouverte) et complètent les `42` décisions initiales pour porter le registre normatif à **`48` décisions closes** (avant `J5` à `52` décisions dans [`docs/adr/0001-architecture.md`](../docs/adr/0001-architecture.md)).

### 4.1 Registre des 6 décisions normatives `GM-FIBCPU-01`–`GM-FIBCPU-06`

| ID | Décision normative tranchée | Preuve / Source |
|---|---|---|
| **`GM-FIBCPU-01`** | **Fast Doubling Takahashi & interdiction du raccourci `1-mul` final (`A1`)** : **REPRENDRE** `advanceUint64Prefix` (`<= 92` intérieur / `<= 93` final sans `F(94)` `u64`), `takahashiCombine` 1-passe fusionnée (`3,25×` BW) et `addTwoInPlace`/`subTwoInPlace` $O(1)$. **ÉCARTER** normativement le raccourci `i == 0` à 1 produit sur tout chemin certifié (`calc`, `list`, `range`, `stride`) : il omet `F(n-1)` (cassant `PROOF_ITEM` v3 et Cassini), ralentit `F(1M)` de `+10,9 %` sous `a² ‖ c²`, et ne change pas la cible GPU `5,09 s` à `100B`. | Audit `A1` + `PoC-8B` Exp 3 |
| **`GM-FIBCPU-02`** | **Symétrie `isFibSymMatrix` (`FibCPU`) & cache fréquentiel `TransformCache` `REV-14` (`A2`/`A4`)** : **ÉCARTER** `MatrixExponentiationCalculator` et Strassen-Winograd (`1,94×–3,35×` plus lents). Conserver la référence auditée `isFibSymMatrix` (`3` produits $p_1=a_1 a_2, p_2=b_1 b_2, p_3=d_1 d_2$ sur `{F(Δ+1), F(Δ), F(Δ-1)}`) et **ADAPTER** **`TransformCache` LRU à clé 64 bits `REV-14` avec séparation de domaine (`0 alloc` clé, `std::span<const uint64_t>`, cap `<= 512 Mio`)** dans `engines/common/transform_cache.hpp` sur la récurrence vectorielle `M1, M2, M3` (`D03`/`D06`, `2` NTT avant + `3` inverses = `5` NTT avec cache `{F_hat(Δ-2), F_hat(Δ-1), F_hat(Δ)}`) pour **`stride` $Q^\Delta$ multi-limbes** (`+22,53 %`–`+24,88 %` mesuré), et `localFFTCache` intra-pas pour `Tripling`/`Quintupling` du `Milestone DAG` (`T05`, `T11`). | Audit `A2`/`A4` + `PoC-8A` + `PoC-8B` Exp 4 |
| **`GM-FIBCPU-03`** | **Chaîne de multiplication CPU C++20 `0-dep` & seuil `--engine auto = 100M` (`A3`)** : **ÉCARTER** la délégation boîte noire à `FibCPU` (sauf oracle `verify --parity` / `tests/`), le portage `bigfft` Fermat (`74`/`147 Gio` OOM), `FFTBasedCalculator` et `-tags gmp`. **ADAPTER** la chaîne C++20 `engines/common/mul_sub.hpp` avec seuils calibrés **`Schoolbook → Karatsuba (32/48 limbes) → Toom-3 (384/512 limbes, +7,6–9,3 % à 1M–10M) → NTT 4-step 3×64b (8 192 limbes = 512 Kibits / 524 288 bits en 24T ; 32 768 limbes = 2 Mibits en 1T)`**. Relever le seuil normatif **`--engine auto` (`fibcpugpu-cpu → fibcpugpu-cuda`) de `10M` à `100M` (`10^8`)** pour `calc`/`list` (`stream` conservant `>= 10^7`), et encadrer honnêtement la projection `C2` CPU-seul à `100B` : **`~82,5 s` (cible AVX2/radix-4-8) à `~160–220 s` (radix-4/Mont scalaire) / `~376 s` (borne brute scalaire `PoC-7`/`PoC-8B`)** `[PROJETÉ]`. | `PoC-8A` + `PoC-8B` Exp 1, 1b, 3 + `PoC-7` |
| **`GM-FIBCPU-04`** | **Parallélisme hybride `8P+16E` `parallelSteal` & fenêtrage `a² ‖ c²` (`A4`)** : **ADAPTER** le vol de travail atomique lock-free `parallelSteal` dans `engines/common/parallel_steal.hpp` pour toutes les boucles parallèles de `fibcpugpu-cpu` (`NTT 4-step`, `Garner`, `carry`, `L1-Tiled`, `+16,28 %` à `+32,33 %` mesurés sur `8P+16E`). Borner le parallélisme externe `a² ‖ c²` à **`[512 limbes (32 Kibits / 32 768 bits), 8 192 limbes (512 Kibits / 524 288 bits))`** sur **`> 16` cœurs** et le **désactiver sur `<= 16` cœurs** (défaut conservateur `[PROJETÉ]`, évitant la régression `2,21×` mesurée à `100K` sous `128` limbes et tout doublement RAM en NTT). | Audit `A4`/`A5` + `PoC-8B` Exp 2, 3 |
| **`GM-FIBCPU-05`** | **Mémoire `BumpAllocator`/Arène, `FormatScientific`, `"FIBC"` v1 & `list.go` (`A5`)** : **REPRENDRE** `"FIBC"` v1 (`StreamWriter` 0-alloc, `validateTopLimb`, `assertEOF`), `opportunisticAddMaxDelta = 64` (aligné `GM-EXACT-07`) et `FormatScientific` par encadrement 128/384 bits côté Go (`internal/fibc`/`internal/oracle`). **ADAPTER** `BumpAllocator` (`save`/`restore`) et `CalculationArena` `2,66×` en tampons C++20 pré-alloués (`0` `malloc` en boucle). **ÉCARTER** `GCController`, `largeWordPools` (cap `4 Gio`) et `ComputeRange` mono-thread (remplacé par `L1-Tiled` 24T `4 024 t/s`). | Audit `A5` |
| **`GM-FIBCPU-06`** | **Protocole de calibration ABBA dans `fibcpugpu bench` sans nouvelle commande (`A5`)** : **ADAPTER** le protocole de mesure entrelacé **ABBA (`3` tours aller-retour, score `stability × decisiveness`)** dans `internal/bench` (`T13`) et exposer l'option facultative **`--calibrate`** sur `fibcpugpu bench` (profil JSON atomique versionné avec signature matérielle et expiration `7` jours, affinant les seuils CPU `Toom-3`/`NTT` et la bascule `CPU→CUDA`). **Aucun ajout de 9e sous-commande noyau** : la grammaire `GM-SYS-04` (`8` sous-commandes noyau + `colab` en `J5`) et le DAG Go verrouillé **`10` paquets / `11` arêtes** (`GM-SYS-09`) demeurent **strictement intacts**. | Audit `A5` + `GM-SYS-04`/`09` |

### 4.2 Carte d'impact normative (`docs/adr/0001-architecture.md` et `FibCPUGPU/README.md`)

| Domaine cible | Ajustement précis porté dans l'architecture (sans casser aucun contrat gelé `J0`–`J5`) |
|---|---|
| **Registre `GM-*` (`ADR-0001`)** | Porter le registre de **`42`** à **`48` décisions `/grill-me` closes** en ajoutant la sous-table **`GM-FIBCPU-01` à `GM-FIBCPU-06`** (`Dossier 08` / `PoC-8`) ; mettre à jour `GM-SYS-03` pour refléter la bascule `--engine auto` à **`N >= 100M`** sur `calc`/`list` (`>= 10M` inchangé sur `stream`). |
| **Moteur CPU (`engines/common/`)** | Ajouter dans `fibcpugpu-cpu` : préfixe `u64 <= 92/93`, fusion Takahashi 1-passe, chaîne adaptative **`SB → KA (32/48) → Toom-3 (384/512) → NTT 4-step 3×64b (8 192 limbes)`**, `parallelSteal` (`8P+16E`), `a² ‖ c²` borné à `[512, 8 192)` limbes, `BumpAllocator` scopé, et `isFibSymMatrix` + `TransformCache REV-14` (`<= 512 Mio`) sur `stride` $Q^\Delta$ ; mentionner l'interdiction du raccourci `1-mul` final sur chemin `PROOF_ITEM` v3. |
| **Projection `Local C2 fibcpugpu-cpu 24T`** | Conserver la cible optimisée AVX2/radix-4-8 (`~0,6 / ~7,4 / ~40,1 / ~82,5 s`) tout en affichant la fourchette réelle sans AVX2 NTT **`~1,5–1,8 s` (`1B`), `~16–20 s` (`10B`), `~85–110 s` (`50B`), `~160–220 s` (`100B`)** (radix-4/Montgomery scalaire) et la borne brute mesurée `PoC-7`/`PoC-8B` (`3,24 s` `1B` → `~376 s` `100B`) `[PROJETÉ]`, en cohérence directe avec les deux bornes de `Dossier 07` § 4.3 (`241,6 s` vs `1 107,7 s` Colab) ; rappeler que `C3` CUDA prend le relais dès `100M` (`8,38 s` à `100B`). |
| **Grammaire CLI `bench`** | Ajouter `--calibrate` et `--profile PATH` en options facultatives de **`fibcpugpu bench`** (aucune 9e sous-commande ; exclusions mutuelles conservées). |
| **En-têtes `engines/common/`** | Compléter la liste d'en-têtes `engines/common/` : ajouter `mul_sub.hpp`, `parallel_steal.hpp`, `transform_cache.hpp`, `bump_arena.hpp`. Le DAG Go `internal/` (`10` paquets / `11` arêtes en `J0`–`J4`, `11`/`12` en `J5`) reste **inchangé**. |
| **Jalons techniques (`T04`–`T13`)** | Préciser le contenu des tickets existants sans en créer de nouveaux : **`T04`** (`mul_sub.hpp` `SB→KA→T3`, `parallel_steal.hpp`, `bump_arena.hpp`, plancher `512` limbes `a² ‖ c²`), **`T05`** (`isFibSymMatrix` + `transform_cache.hpp` `REV-14` `<= 512 Mio` sur `stride` $Q^\Delta$), **`T09`** (NTT 4-step 3×64b `C2` radix-4/Montgomery + seuil `8 192` limbes + `--engine auto = 100M`), **`T11`** (`localFFTCache` intra-pas pour `Tripling`/`Quintupling`), **`T13`** (ABBA 3 tours + `--calibrate` profil JSON atomique dans `internal/bench`). |
| **Pièges vérifiés `PoC-8`** | Consigner les deux pièges vérifiés en `PoC-8` (initialisation CUDA WSL2 `150–255 ms` déplaçant le seuil `auto` à `100M` ; réveil prématuré `a² ‖ c²` à `128` limbes ralentissant `100K` de `2,21×`). |
| **`FibCPUGPU/README.md`** | Ajouter l'entrée **`dossiers/08-audit-algorithmes-fibcpu.md`** dans l'index et actualiser le compteur (`PoC-1`–`PoC-8`, `48` → `52` décisions dans `ADR-0001`). |

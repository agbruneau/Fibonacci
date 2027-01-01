# 13. Moteurs de Calcul Fibonacci (`CPU/` & `GPU/`) — Architecture Détaillée et Vulgarisation

> **Chapitre 13 du Dossier d'Architecture de Solution (DAS 2027)** · **Solution** : Plateforme `Fib` ([`agbruneau/Fibonacci`](../../README.md), modules Go `github.com/agbruneau/Fib/*`) · **Socle normatif** : [`00-gouvernance.md`](00-gouvernance.md), [`03-applicatif-c4.md`](03-applicatif-c4.md), [`04-interoperabilite.md`](04-interoperabilite.md), [`05-donnees.md`](05-donnees.md), [`10-verification-derive.md`](10-verification-derive.md), [`annexes/A1-glossaire.md`](annexes/A1-glossaire.md), [`annexes/A4-references.md`](annexes/A4-references.md) et [`Docs/SAD.md`](../SAD.md) v`3.0.0`.
> **En un coup d'œil** : Ce chapitre explique **comment fonctionnent réellement** les deux moteurs de calcul de la plateforme `Fib` — **`CPU/` (*FibCalc* `v6.0.0`)** et **`GPU/` (*FibTitan*)** — en combinant une vulgarisation accessible (analogies concrètes et exemple pas-à-pas chiffré sur $F(13)$) et la référence technique exacte vérifiée dans le code source (seuils, nombres premiers 64 bits, noyaux ASM/CUDA, Out-of-Core NVMe, protocole `Commit-Then-Challenge` et portée des preuves formelles). Aucune nouvelle sentinelle ni dérogation n'est introduite ici.

---

## 13.1. Vulgarisation : le défi de Fibonacci à l'échelle des milliards de bits

**Synthèse pédagogique.** Calculer $F(10) = 55$ prend une fraction de microseconde sur une calculatrice. Calculer $F(500\,000\,000\,000)$ — un nombre de **347 milliards de bits** (`40,41 GiB` en binaire pur) — exige de contourner deux murs physiques : le temps de calcul de la récurrence naïve et la taille exponentielle des entiers produits. Cette section explique les quatre idées mathématiques et informatiques qui rendent cet exploit possible sur un ordinateur personnel.

### 13.1.1. Pourquoi la récurrence naïve échoue et combien pèse $F(N)$

La définition scolaire $F(k+2) = F(k+1) + F(k)$ suppose d'exécuter $N$ additions séquentielles. À $N = 10^{11}$ (`100B`), même à un milliard d'additions par seconde, il faudrait plus de trois minutes juste pour compter jusqu'à $N$ — sans parler du coût des additions sur des nombres de plusieurs dizaines de gigaoctets, qui grimpe en $O(N^2)$ (plusieurs années de calcul sur une grappe de serveurs).

La taille binaire de $F(N)$ croît linéairement avec $N$ selon le nombre d'or $\varphi = \frac{1+\sqrt{5}}{2}$ :

$$\text{bitlen}(F(N)) \approx N \cdot \log_2(\varphi) \approx 0{,}6942419136306174 \cdot N \text{ bits}$$

| Indice $N$ | Longueur binaire approximative | Taille brute en octets (`8L` o) | Échelle concrète |
|---:|---:|---:|---|
| $13$ | `8` bits | `8` o (`1` limbe) | $F(13) = 233$ — tient dans un seul octet |
| $1\,000\,000$ (`1M`) | `694 242` bits | `~85 KiB` | Un court document texte |
| $100\,000\,000$ (`100M`) | `69,4` Mbits | `~8,3 MiB` | Une photo haute résolution non compressée |
| $10\,000\,000\,000$ (`10B`) | `6,94` Gbits | `~828 MiB` | Un film compressé en définition standard |
| $100\,000\,000\,000$ (`100B`) | `69,4` Gbits | `~8,08 GiB` | Un jeu vidéo complet de taille moyenne |
| $500\,000\,000\,000$ (`500B`) | `347,1` Gbits | `~40,41 GiB` | Près d'un disque Blu-ray double couche |
| $2{,}5 \times 10^{18}$ (borne `Fib`) | $\approx 1{,}74 \times 10^{18}$ bits ($\le 2^{61}$) | `≈ 192,7 Pio` (`217,0 Po`) | Limite `Fib` (`MaxBitlen = 2^61` = `256 Pio` / `288,2 Po`) |

### 13.1.2. *Fast Doubling* de Takahashi : l'exemple exact pas-à-pas pour $F(13)$

Au lieu d'avancer d'un pas à la fois ($1, 2, 3, \dots, N$), le ***Fast Doubling*** double l'indice à chaque étape en lisant les bits de $N$ du plus fort au plus faible. Pour atteindre $N = 10^{11}$, il suffit de **$\lceil \log_2(10^{11}) \rceil = 37$ étapes** au lieu de cent milliards.

La variante de **Takahashi** utilisée dans `CPU/` et `GPU/` (`R1`) maintient l'état $(a, c) = (F(k), F(k-1))$ avec le signe alterné $\delta = 2(-1)^k$ (`+2` si $k$ pair, `-2` si $k$ impair). À chaque bit **intérieur**, seulement **deux carrés** ($s_a = a^2$, $s_c = c^2$) suffisent pour obtenir trois valeurs consécutives :

$$F(2k-1) = s_a + s_c \qquad F(2k) = 3s_a - 2s_c + \delta \qquad F(2k+1) = 4s_a - s_c + \delta$$

Si le bit lu vaut `0`, on garde $(F(2k), F(2k-1))$ ; s'il vaut `1`, on garde $(F(2k+1), F(2k))$. Au **dernier bit** (`i = 0`), la formule finale n'effectue qu'un **seul produit** pour `fib` (un seul carré si $N$ pair pour `lucas`, un seul produit si $N$ impair pour `lucas`, ou deux carrés partagés pour `pair`).

**Trace exacte pour $N = 13$ (`1101₂`, `4` bits `i = 3..0`)**, départ $k = 0$, $(a, c) = (F(0), F(-1)) = (0, 1)$ :

| Étape | Bit lu | État entrée $(k, a, c)$ | Signe $\delta = 2(-1)^k$ | Carrés $(s_a, s_c)$ | Calculs Takahashi | Nouvel état $(k', F(k'), F(k'-1))$ |
|---:|---:|---|---:|---|---|---|
| `i = 3` | **`1`** | `k = 0`, `(0, 1)` | `+2` | `(0, 1)` | $F(1) = 4\cdot 0 - 1 + 2 = 1$ ; $F(0) = 3\cdot 0 - 2\cdot 1 + 2 = 0$ | **`k = 1`, `(1, 0)`** |
| `i = 2` | **`1`** | `k = 1`, `(1, 0)` | `-2` | `(1, 0)` | $F(3) = 4\cdot 1 - 0 - 2 = 2$ ; $F(2) = 3\cdot 1 - 2\cdot 0 - 2 = 1$ | **`k = 3`, `(2, 1)`** |
| `i = 1` | **`0`** | `k = 3`, `(2, 1)` | `-2` | `(4, 1)` | $F(6) = 3\cdot 4 - 2\cdot 1 - 2 = 8$ ; $F(5) = 4 + 1 = 5$ | **`k = 6`, `(8, 5)`** |
| `i = 0` *(finale)* | **`1`** | `k = 6`, `(8, 5)` | `+2` | *1 seul produit* | $(2a - c)(2a + c) + \delta = (16 - 5)(16 + 5) + 2 = 11 \times 21 + 2$ | **$F(13) = 233$** |

**Bonus `pair` (`F(13)` et `L(13)`)** : depuis les deux carrés du dernier état $(s_a, s_c) = (8^2, 5^2) = (64, 25)$ et $\delta = +2$, une seule passe linéaire livre aussi le nombre de Lucas : $L(13) = 10 s_a - 5 s_c + 3\delta = 640 - 125 + 6 = 521$ (vérification par l'identité de Pell : $521^2 - 5 \cdot 233^2 = 271\,441 - 271\,445 = -4 = 4(-1)^{13}$).

### 13.1.3. L'échelle des multiplications et pourquoi la base 10 est bannie

En *Fast Doubling*, la dernière étape représente à elle seule environ la moitié du temps total : toute la performance dépend donc de la vitesse de multiplication de deux grands entiers. La plateforme `Fib` change dynamiquement de méthode selon la taille des nombres, exactement comme on passe du calcul mental à la machine-outil industrielle.

```mermaid
flowchart LR
    A["Petits mots\n(< 40 limbes)\nCalcul mental / école\nO(n^2)"] --> B["Taille moyenne\n(>= 40 limbes)\nKaratsuba\nCahier en demies\nO(n^1,585)"]
    B --> C["Grande taille\n(> 220 000 bits)\nFermat FFT\nSpectre de fréquences\nO(n log n)"]
    C --> D["Très grande taille\n(>= 192 Mi limbes / GPU)\nNTT 3x64 + Garner\n3 traducteurs 64 bits\nO(n log n) exact"]
    D --> E["Dépasse RAM / VRAM\nToom-Cook {6..2}\nPuzzle sur tiroirs NVMe\nOut-of-Core R3"]
```

| Étage algorithmique | Analogie pédagogique | Principe clé | Complexité |
|---|---|---|---|
| **École (`basicMul` / `basicSqr`)** | **Calcul mental et feuille quadrillée** | Multiplie chaque chiffre par chaque autre ; quasi imbattable quand les nombres tiennent dans le cache L1 du processeur. | $O(n^2)$ |
| **Karatsuba** | **Cahier plié en deux colonnes** | Découpe chaque nombre en deux moitiés et remplace `4` multiplications par `3` grâce à une soustraction maligne. | $O(n^{1{,}585})$ |
| **Toom-Cook `{2..6}`** | **Puzzle géant sur une petite table** | Généralise Karatsuba en $k$ morceaux (évalués en des points simples, multipliés séparément, puis interpolés) ; idéal pour découper un produit géant sur disque NVMe (`GPU/` $\mathcal{R}_3$). | $O(n^{\log_k(2k-1)})$ |
| **Fermat FFT** | **Accordeur acoustique** | Convertit les entiers en ondes (transformée de Fourier rapide mod $2^m+1$), multiplie fréquence par fréquence, puis recompose le nombre. | $O(n \log n)$ |
| **NTT `3×64` + CRT Garner** | **Trois traducteurs en 64 bits** | Effectue la FFT en arithmétique *exacte* (sans virgule flottante) modulo `3` nombres premiers de 64 bits, puis fusionne leurs `3` réponses en un résultat exact de 192 bits par le théorème des restes chinois. | $O(n \log n)$ exact |

**Pourquoi la plateforme bannit la base 10 (`NoBase10Residuals`).** Nos ordinateurs manipulent nativement des mots de `64` bits (**limbes** `uint64`, base $2^{64}$). Convertir un entier de `40,41 GiB` (`F(500B)`) en chaîne décimale de `104,5` milliards de chiffres coûterait une quantité prohibitive de divisions et casserait les performances et la mémoire. `Fib` conserve donc les résultats exclusivement en limbes binaires (`"FIBC"` / `"LUCC"` v1) et affiche un aperçu humain en **$O(1)$ temps et zéro flottant `float64`** grâce à **`sci61`** (arithmétique d'intervalles `768` bits donnant jusqu'à `34` chiffres significatifs exacts, ex. `F(500B) ≈ 4.363971e+104493820124`).

---

## 13.2. Moteur `CPU/` — *FibCalc* `v6.0.0` : du code Go pur au silicium ASM

**Synthèse architecturale.** [`CPU/`](../../CPU/docs/ARCH.md) est un calculateur autonome en RAM réécrit en Go natif `[]uint64` sans état global métier ([`ADR-0019`](../../CPU/docs/adr/0019-native-uint64-stateless-rewrite.md), `0 unsafe`, `0 //go:linkname`, `0 //nolint`, `0 #nosec`, `0 runtime.ReadMemStats`, `3` dépendances Go directes : `x/sync`, `x/sys`, et `rapid` pour les tests). Son graphe d'imports `9/7` (`9` paquets, `7` arêtes internes directes, feuilles pures `internal/arith` et `internal/fibc`) est verrouillé par bijection AST dans `CPU/internal/arch_test.go`.

```mermaid
flowchart TB
    CLI["cmd/fibcalc -> internal/cli\n37 drapeaux · 21 FIBCALC_*\nPré-vol RAM/disque · 0 unsafe"]
    CLI -->|"Calculate / Stream*"| FIB["internal/fib\nRunner · Arena (~2,66x)\nGCController monotone · budget.go"]
    CLI --> CERT["internal/cert -> internal/fibc\nOracle Q128 · Binet 832b · Pell\nTitanCert v1/v1.1/v1.2 · sci61"]
    FIB --> FAST["fast : Takahashi\n(2 carrés/bit intérieur,\n1 produit final)"]
    FIB --> MAT["matrix : FibSym\n(3 produits / carré 2\nStrassen-Winograd · LocalFFTCache)"]
    FIB --> ALL["all (défaut CLI)\nfast || matrix\nÉgalité bit à bit (exit 3)"]
    FAST --> ARITH["internal/arith (Engine sans état)"]
    MAT --> ARITH
    ALL --> ARITH
    ARITH --> T1["Palier 1 : basicMul (<40)\nbasicSqr (12..80) · Karatsuba"]
    ARITH --> T2["Palier 2 : Fermat FFT\n> 220 000 bits · récursif > 704 limbes"]
    ARITH --> T3["Palier 3 : NTT 3x64 5-smooth\n>= 192 Mi limbes (1 536 MiB)\nDirect vs Compact (< 48 GiB)"]
    T3 --> ASM["61 noyaux ASM (0 zmm)\n31 amd64 BMI2/ADX + 30 arm64\nRepli purego · default.pgo"]
```

### 13.2.1. Algorithmes `fast`, `matrix`, `all` et seuils de bascule vérifiés

En plus du *Fast Doubling* (`-algo fast`), `CPU/` embarque un second moteur mathématiquement indépendant (`-algo matrix`) fondé sur les puissances de la matrice symétrique de Fibonacci $Q = \begin{pmatrix} 1 & 1 \\ 1 & 0 \end{pmatrix}$ (`FibSym`, exploitant $b = c$ et $a - d = b$) : `multiplyMatrixFibSymmetric` n'exécute que **`3` produits** (`p1 = a1*a2`, `p2 = b1*b2`, `p3 = d1*d2`), `squareFibPowerMatrix` seulement **`2` carrés**, et `multiplyFinalMatrixEntry` **`2` produits** en mode `fib` (sans produit supplémentaire pour `lucas` via $L(N) = F(N) + 2F(N-1)$). Hors structure symétrique, le repli **Strassen-Winograd** (`multiplyMatrixStrassen`) s'active au-delà de `DefaultStrassenThreshold = 1_024` bits (`2_048` sur `< 4` CPU). Le cache `LocalFFTCache` (`localFFTCacheInlineCap = 14`, tableau pile en lecture seule) accélère exclusivement `executeMatrixFFTProducts`. Par défaut, `-algo all` exécute `fast` et `matrix` en parallèle et compare leurs résultats bit à bit (`exit 3` si divergence).

| Étage / Mécanisme | Seuil ou constante exacte (`[VÉRIFIÉ]`) | Symbole et fichier source |
|---|---|---|
| **Préfixes `uint64` directs** | `MaxFibUint64 = 93` (`fib`), `MaxLucasUint64 = 92` (`lucas`/`pair` et intérieur) | `CPU/internal/fib/types.go`, `fast.go` (`advanceUint64Prefix`) |
| **Palier 1 — Multiplication** | `ny < 40` → `basicMul` ; `ny >= 40` → `karatsubaTile` | `CPU/internal/arith/karatsuba.go` (`karatsubaThreshold = 40`) |
| **Palier 1 — Carré** | `n < 12` → `basicMul` ; `12 <= n <= 80` → `basicSqr` (pile `[160]uint64`) ; `n > 80` → `karatsubaSqr` | `CPU/internal/arith/karatsuba.go` (`basicSqrThreshold`, `karatsubaSqrThreshold`) |
| **Palier 1 → 2 — Fermat FFT** | `BitLen > 220_000` bits (`-1` désactive) ; table `fftSizeThreshold[3..15]` jusqu'à `900 Mi` bits | `CPU/internal/arith/nat.go` (`DefaultFFTThresholdBits = 220_000`) |
| **Fermat récursif négacyclique** | Résidu `n > 704` limbes (hébergé sur `Bump`) | `CPU/internal/arith/nat.go` (`DefaultFermatRecLimbs = 704`) |
| **Palier 2 → 3 — NTT `3×64` `5-smooth`** | `combinedLimbs >= 192 << 20` (`201 326 592` limbes = **`1 536 MiB`**, $N \approx 18\,559\,671\,542$) | `CPU/internal/arith/nat.go` (`DefaultNTTThresholdLimbs`), `engine.go:399` |
| **NTT Direct vs Compact (`N/2`)** | Compact ssi `0 < MemoryLimitBytes < 48 GiB` ; **uniquement sur `MulNTTFinal`** (`SqrNTT` et finale `pair` toujours Direct) ; repli si `half < 64` | `CPU/internal/fib/types.go` (`CompactNTTMemoryThreshold`), `fast.go:349`, `ntt_3p64.go` |
| **Parallélisme externe** | Défaut `16_384` bits (`0` / `16_384` / `32_768` adaptatif) ; fenêtre Fermat `(1M, 4M]` bits ; NTT jamais parallèle en externe | `CPU/internal/fib/types.go`, `fast.go:79` |
| **Combine parallèle** | `parallelCombineThresholdLimbs = 65_536`, `combineChunkLimbs = 65_536` | `CPU/internal/fib/fast_combine.go` |

### 13.2.2. Les trois nombres premiers NTT `5-smooth`, CRT Garner 192 bits et `61` noyaux ASM

Le terme **`5-smooth`** désigne les longueurs de transformée $N = r_0 \cdot 2^k$ ($r_0 \in \{1, 3, 5\}$, $k \in [10, 32]$), tuilées en bandes de `16` colonnes (`nttColStripWidth = 16`, `nttTilePad = 8`, `nttMinParallelElem = 1 << 14`). Chaque nombre premier $P_i$ vérifie $3 \mid (P_i - 1)$ et $5 \mid (P_i - 1)$, et leur produit `P1 · P2 · P3` couvre exactement **`192` bits** (`CPU/internal/arith/ntt_primes.go`) :

| Premier | Formule exacte | Valeur décimale | Hexadécimal | Racine $g_i$ | $2$-adicité | Particularité arithmétique |
|---|---|---|---|---:|---:|---|
| **`P1`** (Goldilocks) | $2^{64} - 2^{32} + 1$ | `18446744069414584321` | `0xffffffff00000001` | `7` | `32` | Réduction rapide sans division (`nttEps1 = 0x00000000ffffffff`) |
| **`P2`** (Solinas) | $2^{64} - 2^{40} + 1$ | `18446742974197923841` | `0xffffff0000000001` | `19` | `40` | `nttEps2 = 0x000000ffffffffff` |
| **`P3`** (Montgomery) | $2^{64} - 241 \cdot 2^{32} + 1$ | `18446743038622433281` | `0xffffff0f00000001` | `7` | `32` | $R = 2^{64}$, `nttP3NInv = 0xffffff0effffffff`, `nttP3R2 = 0x00d593eeffff1d20` |

**Reconstruction CRT Garner 192 bits en place** (`nttGarnerCarryInPlace`, blocs `nttGarnerChunkWords = 65_536`) : la passe 1 calcule $x_2 = (r_2 - r_1) P_1^{-1} \bmod P_2$ (`nttP1InvP2 = 0xfffffefffefeff01`), puis la passe 2 parallèle calcule $x_3 = (r_3 - (r_1 + x_2 P_1))(P_1 P_2)^{-1} \bmod P_3$ et accumule $r_1 + x_2 P_1 + x_3 P_1 P_2$ (`nttP12Lo = 0xfffffeff00000001`, `nttP12Hi = 0xfffffeff00000101`) avec retenue locale `(cLo, cHi)`, suivie d'une propagation séquentielle inter-blocs (`propagateCarryRange`, *fail-closed* si retenue résiduelle non nulle).

**Inventaire vérifié des `61` noyaux assembleur Plan 9 (`0` instruction `zmm`, zéro chute thermique AVX-512)** :

| Architecture | Fichier arithmétique de base | Fichier NTT / Garner | Total noyaux ASM | Dispatch / Repli |
|---|---|---|---:|---|
| **`amd64`** | `internal/arith/arith_amd64.s` (**`11`** : `addVV`, `subVV`, `addVW`, `subVW`, `shlVU`, `shrVU`, `addMulVVW`, `mulAddVWW`, `addMulVVWBMI2`, `addSubVV`, `negVV`) | `internal/arith/ntt_amd64.s` (**`20`** : `6` pointwise, `6` DIF/DIT small, `6` DIF/DIT radix-4, `2` Garner) | **`31`** | `cpu.X86.HasBMI2 && cpu.X86.HasADX` |
| **`arm64`** | `internal/arith/arith_arm64.s` (**`10`** : mêmes noyaux sans `addMulVVWBMI2`) | `internal/arith/ntt_arm64.s` (**`20`** : équivalents `*ARM64`) | **`30`** | Natif ARMv8 |
| **`purego`** | `arith_ref.go` (`10` fonctions) | `ntt_ref.go` (`20` fonctions + Radix-2/3/5 portables) | Repli Go pur | `-tags purego` ou `ForcePureGo = true` |

**Optimisation guidée par profil (PGO)** : `CPU/cmd/fibcalc/default.pgo` (**`253 372` octets** exacts, compilé automatiquement par `-pgo=auto`).

### 13.2.3. Gestion mémoire déterministe et performances `[MESURÉ]`

Pour ne pas étouffer le ramasse-miettes Go sur des tableaux de plusieurs gigaoctets, `CPU/` fonctionne comme un **atelier à tableau blanc réutilisable** : on efface et réutilise toujours les mêmes zones mémoire plutôt que d'en demander de nouvelles à l'OS.

- **`Arena` (`internal/fib/arena.go`)** : `5` emplacements non-aliasés (slicing 3 indices `[a:b:b][:0]`) activés pour `n > 1000`, `slotLimbs = limbsNeeded/2 + limbsNeeded/32 + 512`, soit **`≈ 2,66×`** `limbsNeeded`. Avant le produit géant final NTT, `releaseArenaBeforeGiantFinal` purge l'arène et les grands pools pour rendre immédiatement la mémoire à l'OS (`MaxPooledBitLen = 50M`).
- **`Bump` (`internal/arith/bump.go`)** : allocateur contigu $O(1)$ (`save`/`restore`/`Reset`/`Release`) en `4` paliers (`4 096`, `65 536`, `1 048 576`, `16 777 216` limbes).
- **Cache LRU de plans NTT (`internal/arith/ntt_plan.go`)** : **`64 MiB`** (`DefaultNTTPlanCacheBytes`), plafonné à **`18`** entrées (`nttPlanCacheMaxEntries`).
- **Libération NTT graduée (`nttMaybeGC`, `ntt_3p64.go`)** : `<= 16M` limbes réutilisés dans le pool (`0` GC), `(16M, 64M)` `runtime.GC()`, `>= 64M` `debug.FreeOSMemory()`.
- **`GCController` monotone (`internal/fib/gc_control.go`)** : actif en mode `auto` dès `GCAutoThreshold = 1_000_000` (`GOGC = -1`, `GOMEMLIMIT = max(3·Sys, 2·EstimateMemory(n))` mesuré par `/memory/classes/total:bytes`, sans jamais écraser un `GOMEMLIMIT` utilisateur explicite). Porte l'un des `2` seuls globaux autorisés dans `CPU/` (`gcGlobalMu`).
- **Budget deux régimes (`internal/fib/budget.go`)** : autour du coude `NTTBudgetKneeBytes = 1 536 MiB`, l'estimation passe de `6×state + 10×fft + 2×overhead` (ex. `100M` = `1,29 GiB`, `1B` = `2,71 GiB`, `10B` = `15,81 GiB`, `18,55B` = `28,25 GiB`) à `max(6×knee, 1×b) + max(10×knee, 3×b) + 2×knee` (`18,56B` = `28,26 GiB`, `50B` = `28,26 GiB`, `100B` = `37,51 GiB`, `200B` = **`68,92 GiB`** exacts). **Mode Compact vs Direct** *(analogie : démonter un canapé en deux moitiés pour passer par une porte plus étroite)* : à `100B`, le mode Compact plafonne le pic à `28,335 GiB` contre `40,511 GiB` en Direct (`+25 %` de temps).

**Chiffres `[MESURÉ]`** (Intel Core Ultra 9 275HX, 24 threads, 63,38 GiB DDR5, `go1.27.5`, [`CPU/docs/PERFORMANCE.md`](../../CPU/docs/PERFORMANCE.md)) :

| Mesure (`CPU/`) | Résultat `[MESURÉ]` | Détails / Empreinte `SHA-256[:12]` |
|---|---|---|
| **Gains v5 → `v6.0.0`** (ABBA `n = 8`) | `BenchmarkFibonacci` **`-6,37 %`** (`-12,92 %` allocs) · `BenchmarkNTT` **`-22,97 %`** (`-94,57 %` allocs) | `FastDoubling/1M` : `1,433 ms` (**`-35,54 %`**) ; `10M` : `11,74 ms` ; `100M` : `73,73 ms` (**`-11,16 %`**) ; `MatrixExp/100M` : `201,1 ms` (`-4,34 %`). |
| **Gains ASM BMI2/ADX & PGO** | **`-56,75 %`** (`2,31×`) isolé sur `20/20` noyaux (`GarnerCarryPass1` `-63,76 %`) · **`-29,73 %`** `BenchmarkNTT` · PGO **`-2,59 %`** | Comparé à `-tags purego` et `-pgo=off` (ABBA `n = 8`, [`ADR-0018`](../../CPU/docs/adr/0018-ntt-asm-amd64-arm64.md)). |
| **`F(1B)`** *(Fermat, pré-PGO)* | **`0,695 s`** · RAM `1,651 GiB` (`gc = 0`) | `c084099bdc04` |
| **`F(10B)`** *(Fermat, pré-PGO)* | **`7,374 s`** · RAM `9,977 GiB` (`gc = 0`) | `725499faec5b` (parité `64/64` avec `GPU/`) |
| **`F(50B)`** *(NTT Direct, post-PGO)* | **`50,710 s`** · RAM `20,229 GiB` | `684aaf382834` |
| **`F(100B)`** *(NTT Direct, post-PGO)* | **`104,375 s`** · RAM `40,511 GiB` | `a958718e6c54` (parité `64/64` avec `GPU/`) |
| **`F(100B)`** *(NTT Compact `-memory-limit 44G`)* | **`130,519 s`** · RAM **`28,335 GiB`** | `a958718e6c54` (`-30 %` de RAM pour `+25 %` de durée) |

---

## 13.3. Moteur `GPU/` — *FibTitan* : du registre 64 bits à l'Out-of-Core NVMe

**Synthèse architecturale.** [`GPU/`](../../GPU/docs/ARCH.md) adopte une **séparation bicéphale stricte** ([`ADR-0001`](../../GPU/docs/adr/0001-architecture-fibtitan.md)) : d'un côté un **orchestrateur Go `1.26.1` `0-dep`** (`0 go.sum`, `0 package.json`, DAG **`11/13/4`**, `unsafe` confiné aux `3` appels Win32 `kernel32.dll` de `GPU/internal/sysinfo/probe_windows.go`) qui planifie, vérifie et scelle les preuves ; de l'autre, **deux workers natifs C++20 / CUDA C++20 sans aucune bibliothèque externe** (`readelf -d` interdit `libcudart`, `libcufft`, `libgmp`, `libzstd`, `libcrypto`, `libssl`, `liburing`, `libaio.so`) : `fibtitan-cpu` (`-march=x86-64-v3`/`armv8.2-a`, `0 zmm`, **`SHA-NI` `4,34 Go/s`** `[MESURÉ]`, NTT 24T **`9,85×`** `[MESURÉ]`) et `fibtitan-cuda` (`--cudart static`, `-mno-avx512f`, `sm_80..sm_120` + PTX `compute_120`).

```mermaid
flowchart TB
    IN["fibtitan calc / list / campaign\nOrchestrateur Go 0-dep (DAG 11/13/4)"]
    IN --> PLAN["internal/sysinfo\nPlanExecution + SolveOptimalToomChain\nCalibration B_leaf_GPU (D-02)"]
    PLAN -->|"N <= 93 fib / 92 lucas, pair"| R0["R0 : uint64-registers\nEn processus (< 1 ms, 0 o disque)"]
    PLAN -->|"N <= 50M auto / --engine inproc"| R1["R1 : inproc-big-int\nTakahashi + Milestone DAG\n(<= 100 000 cibles, 0 subprocess)"]
    PLAN -->|"parentLimbs <= LeafLimbs"| R2["R2 : Feuille unique NTT 15-smooth\n(fibtitan-cuda ou fibtitan-cpu)\nRTX 5080 : jusqu'à ~F(37,1B) · 0 o disque"]
    PLAN -->|"parentLimbs > LeafLimbs"| R3{"R3 : Out-of-Core Toom-Cook\n{6, 5, 4, 3, 2} · SB2x2 / SB3x3"}
    R3 -->|"Tient dans RAM - 6 GiB"| R3R["ooc-toom-ram (100%_RAM)\nF(100B) = 22,43-23,91 s · 0 o disque"]
    R3 -->|"Dépasse la RAM"| R3D["OOC NVMe : SlabFile 3 étages\nio_uring_direct -> pread_pool_direct -> buffered_fadvise\nPUNCH_HOLE 4 MiB · D-08 (0 o résiduel) · --resume"]
    R2 --> IPC["Protocole IPC JSONL v4\nCommit-Then-Challenge (TB-3)"]
    R3R --> IPC
    R3D --> IPC
```

### 13.3.1. Les quatre régimes $\mathcal{R}_0$–$\mathcal{R}_3$ et le `Milestone DAG`

| Régime | Condition exacte (`[VÉRIFIÉ]`) | Exécution & mémoire | Plafond typique (RTX 5080 `16 GiB` WDDM) |
|---|---|---|---|
| **`R0`** (`uint64-registers`) | `N <= 93` (`R0MaxIndex`) pour `fib`, `N <= 92` (`r0LucasMaxIndex`) pour `lucas`/`pair` | En processus Go, `4 096 o` RAM, `0 o` disque, `< 1 ms` | $F(93) < 2^{64}$, $L(92) < 2^{64} < L(93)$ |
| **`R1`** (`inproc-big-int`) | `--engine inproc`, ou `--engine auto` avec `N <= 50_000_000` (`R1AutoMaxIndex`) sans `--leaf-limbs` ni `--resume` | Takahashi `2` carrés + `Milestone DAG` (`dag.BuildPlan`, `<= 100_000` cibles, opérateurs `SMALL`, `ADD_DELTA <= 64`, `TRIPLE`, `DOUBLE`, libération `FreeParents`) | `N <= 50M` (`0` appel `nvidia-smi`, `0` sous-processus) |
| **`R2`** (`direct-15smooth`) | Worker natif, `parentLimbs <= LeafLimbs` (`parentLimbs = Limbs/2 + 2`) | Feuille NTT unique en VRAM (`4 × leafBytes` CUDA) ou RAM (`10 × leafBytes` CPU), `0 o` disque | `B_leaf_GPU = 1,50 GiB` (`3 << 26` limbes), jusqu'à `~F(37,1B)` |
| **`R3`** (`ooc-toom-ram` / OOC NVMe) | Worker natif, `parentLimbs > LeafLimbs` | `100%_RAM` sous `RAMAvail - 6 GiB`, sinon dalles `SlabFile` NVMe sous marge physique `35 GiB` | `~F(241B)` en RAM (`50,98 GiB`), jusqu'à $2{,}5 \times 10^{18}$ sur disque |

### 13.3.2. Les `12` kernels CUDA (`0` spill PTX `300/300`), triade `15-smooth` et staging PCIe

Contrairement à `CPU/` (`5-smooth`), `GPU/` exploite des longueurs de transformée **`15-smooth`** jusqu'à `MAX_15SMOOTH_NTT_LEN = 15 << 32 = 64_424_509_440` en utilisant la **même triade exacte de nombres premiers 64 bits** (`GPU/engines/common/primes_3p64.hpp`) : `P1 = 2^64 - 2^32 + 1` (`G1 = 7`), `P2 = 2^64 - 2^40 + 1` (`G2 = 19`) et `P3 = 2^64 - 241·2^32 + 1` (`G3 = 7`), offrant une marge dynamique vérifiée de **`28,09` bits** au-dessus de `MAX_15SMOOTH_NTT_LEN · (2^64 - 1)^2`.

- **Les `12` kernels `__global__`** (`GPU/engines/cuda/src/cuda_leaf_15smooth.cu`, vérifiés `300/300` instanciations — `12 × 5` archs `sm_80, sm_86, sm_89, sm_90, sm_120` — à **`0` stack frame et `0` spill PTX**) :
  1. Pré/post-traitement : `k_reduce_pad_u64`, `k_reduce_from_tail` (`2`).
  2. Têtes Winograd-3/5 (`15-smooth`) : `k_dft_head_15smooth_fwd`, `k_dft_head_15smooth_inv` (`2`).
  3. NTT 4-step Bailey : `k_bailey_col_ntt_256`, `k_bailey_twiddle_transpose_32x33`, `k_bailey_row_ntt_256`, `k_bailey_row_sqr_roundtrip_256`, `k_pointwise_sqr_mul` (`5`).
  4. **CRT `GPU-Garner` 192 bits** (`19,35 ms` `[MESURÉ]` sur feuille `1,50 GiB`) : `k_gpu_garner_local`, `k_gpu_carry_scan_blocks`, `k_gpu_carry_propagate` (`3`).
- **Double staging PCIe `128 MiB`** (`PINNED_STAGE_MAX_WORDS = 8 << 20`, soit `2 × 64 MiB` épinglés) : *analogie des deux chariots en va-et-vient entre l'entrepôt (RAM) et l'atelier (GPU)* — pendant que le GPU calcule sur le premier tampon, le second transfère déjà la tranche suivante via DMA.
- **Contrainte VRAM WDDM & calibration `B_leaf_GPU` (`D-02`)** : sous Windows WDDM (`<= 20 GiB`), `fibtitan-cuda` plafonne son budget à **`12,25 GiB`** (`12 544 MiB` : `12,00 GiB` de tampons + `256 MiB` d'auxiliaires ; pic mesuré `12 295 MiB`, `VmHWM = 6 406 MiB`). Les paliers de feuille calibrés vont de `1,50 GiB` (`16G` / `T4`) à `2,50 GiB` (`L4`), `4,00 GiB` (`A100 40G`), `8,00 GiB` (`A100/H100 80G`) et `10,00 GiB` (`G4 96G`). Côté CPU, `ntt_15smooth_3p64.hpp` tuile en cache L1 (`L1_SUB_NTT_LEN = 4096`).

### 13.3.3. Vulgarisation Out-of-Core $\mathcal{R}_3$ : Toom-Cook sur disque, `SlabFile`, `PUNCH_HOLE` et `D-08`

Quand un calcul dépasse même la RAM totale de la machine (comme `F(500B)` ou les paliers `F(1T)..F(4,39T)`), `FibTitan` transforme le SSD NVMe en extension calculée de la mémoire grâce à quatre mécanismes :

1. **Toom-Cook sur disque (`{6, 5, 4, 3, 2}` et modes compacts `SB2x2`/`SB3x3`)** — *Analogie du puzzle sur petite table* : au lieu d'étaler toutes les pièces sur une table de cuisine de `12,25 GiB`, on range les sous-blocs dans des tiroirs numérotés sur le NVMe, on ne monte sur la table qu'une feuille de `1,50 GiB` à la fois, et on recolle les morceaux dans un accumulateur signé (`SignedSlab::assert_positive_or_zero`, inverses impairs exacts mod $2^{64}$ `INV_MOD64_{3..7875}`). Le solveur `SolveOptimalToomChain` (`GPU/internal/sysinfo/toom.go`) choisit la chaîne minimisant `T_GPU + T_NVMe` sous `6 GiB` de réserve RAM OS.
2. **`SlabFile` Linux à `3` étages & `HugeU64Vec`** (`GPU/engines/common/slab_file.hpp`, sondé sans `unsafe` via syscall `425 = __NR_io_uring_setup`) :
   - Étage 1 : **`io_uring_direct`** (`O_DIRECT`, `queue_depth = 16`, blocs `2 MiB`, `0 liburing`).
   - Étage 2 : **`pread_pool_direct`** (`O_DIRECT`, pool `2..4` threads, défaut `2`, `0 libaio`).
   - Étage 3 : **`buffered_fadvise`** (repli avec `POSIX_FADV_DONTNEED`).
   - Tampons mémoire alignés **`HugeU64Vec` `2 MiB` THP** (`MADV_HUGEPAGE` dès `262_144` limbes) pour réduire les défauts TLB.
3. **Perforation `FALLOC_FL_PUNCH_HOLE` (`4 MiB`)** — *Analogie du bloc-notes à anneaux* : dès qu'une dalle brouillon est consommée, `punch_consumed_prefix` signale au système de fichiers (`ext4` sur VHDX `SparseFile`) que ces blocs de `4 MiB` (bornés `[4 KiB, 16 MiB]`, préallocation `64 MiB` `KEEP_SIZE`) peuvent être physiquement recyclés *en cours de calcul*.
4. **Règle `D-08`, checkpoints et profils A/B** : `purgeRunArtifacts` garantit **`0 o` résiduel** en sortie normale, erreur, timeout ou signal. En campagne longue, les checkpoints **`fibtitan-ckpt-v1`** (`--resume`, domaine `FIBTITAN-CKPT-V1`, signature Ed25519 distincte `FIBTITAN-CKPT-SIG-V1`, verrou `flock`, `O_NOFOLLOW`, double état `state_a.fibc`/`state_b.fibc`) permettent de reprendre après interruption. **Profil A** cible `C:` local (`~412 GiB` utiles, marge `35 GiB`, contrôle `MinReclaimRatio = 0,90` sur VHDX `SparseFile`, rejet *fail-closed* de `FAT32`/`fuse.drivefs`/`G:`) ; **Profil B** cible un volume NVMe dédié (`>= 515 GiB` libres / `>= 1 To`) avec coupe-circuits **`--max-tbw-gib 2500`** et **`--min-nvme-gbs 3.0`**.

### 13.3.4. Chiffres `[MESURÉ]` et `[PROJETÉ]` (`GPU/docs/PERFORMANCE.md`)

Station de mesure `[MESURÉ]` : Intel Core Ultra 9 275HX (`50,98 GiB` WSL2), **RTX 5080 Laptop** (`16 303 MiB`, `sm_120`).

| Palier | Régime / Profil | Durée | RAM / VRAM | Disque pic / résiduel | Statut & `SHA-256[:12]` |
|---|---|---|---|---|---|
| **`F(10B)` `fib`** | `R2` RTX 5080 (`0 CU`) | **`2,03 s`** (`2 032 ms`) | `1,87 GiB` | `0 o` / `0 o` | `[MESURÉ]` · `725499faec5b` |
| **`F(10B)` `fib`** | `R2` Colab `T4` (`0,04 CU`) | **`11,04 s`** (`11 037 ms`) | `1,86 GiB` | `0 o` / `0 o` | `[MESURÉ]` · `725499faec5b` |
| **`pair(10B)`** | `R2` RTX 5080 (`TitanCert v1.2`) | **`2,72 s`** (`+34 %`) | `2,27 GiB` | `0 o` / `0 o` | `[MESURÉ]` · `725499faec5b` / `2938c1eb7e42` |
| **`F(100B)` `fib`** | `R3` `ooc-toom-ram` (`Toom-3`) | **`22,43–23,91 s`** | `21,80 GiB` | `0 o` / `0 o` | `[MESURÉ]` · `a958718e6c54` |
| **`F(500B)` `fib`** | `R3` OOC NVMe (`Toom-[4,4]`) | **`25 min 33,7 s`** | `46,04 GiB` (`0` swap) | **`80,82 GiB` / `0 o`** | `[MESURÉ]` · `52c64c3a69be` |
| **`fibtitan verify`** | Vérification `TitanCert` | **`8–10 ms`** | $O(1)$ | `0 o` | `[MESURÉ]` (`10 ms` sur `F(500B)`) |
| **`F(1T)`..`F(2,42T)`** | **Profil A** (`C:` `~412 GiB`, `0 CU`) | `18–28 min` (`1T`) à `> 60 min` (`2,42T`) | `<= 46 GiB` | `161,6`–`350,2 GiB` (`<= 395` ckpt) | `[PROJETÉ]` (non exécuté) |
| **`F(3,21T)`..`F(4,39T)`** | **Profil B** (NVMe `>= 1 To`) | `~2,3–5,5 h` local / `<= 60 min` VM | `<= 46 GiB` | `592,7`–`827,9 GiB` | `[PROJETÉ]` (non exécuté) |

---

## 13.4. Preuve cryptographique, formats binaires et vérification croisée

**Synthèse architecturale.** Un calcul de `40 GiB` sur un GPU ou un SSD comporte un risque non nul de corruption silencieuse (*silent data corruption*, rayon cosmique, bogue pilote, bit-flip mémoire). La plateforme `Fib` rend **toute erreur détectable en `8–10 ms`** grâce à trois couches complémentaires : des trames binaires strictes, le protocole `Commit-Then-Challenge` (IPC JSONL v4) et un oracle mathématique identique dans `CPU/`, `GPU/` et le navigateur (`titancert-wasm`).

### 13.4.1. Vulgarisation `Commit-Then-Challenge` : l'enveloppe scellée

*Analogie* : imaginez un élève (le worker natif C++/CUDA) qui rend un examen de plusieurs milliards de chiffres. Pour éviter qu'il ne « devine » ou n'adapte sa réponse au correcteur, il doit **d'abord glisser son résultat et ses empreintes dans une enveloppe scellée** (`COMMIT_ITEM`). Seulement **après** réception du scellé, le professeur (l'orchestrateur Go) lance des dés cryptographiques pour tirer `16` à `32` nombres premiers aléatoires de `63` bits (`CHALLENGE_ITEM`) et exige le reste de la division du nombre géant par chacun d'eux (`PROOF_ITEM`). Comme la probabilité qu'un résultat corrompu passe tous les tests modulaires est inférieure à $2^{-992}$ (`k = 16`) voire $2^{-1984}$ (`k = 32`), toute corruption accidentelle est démasquée instantanément. *(Limite honnête documentée dans `GPU/internal/protocol/protocol.go` : face à un prouveur malveillant byzantin, seul le contrôle binaire intégral `--format bin` donnant `VERIFIED_END_TO_END` ou la comparaison croisée `CompareCerts` fait foi.)*

```mermaid
sequenceDiagram
    autonumber
    participant GO as Orchestrateur Go (fibtitan)
    participant WK as Worker natif (CPU / CUDA)
    participant WASM as Vérificateur titancert-wasm (navigateur)

    GO->>WK: Lancement sans shell (SEC-EXEC-01) + INIT (JSONL v4)
    WK-->>GO: PROGRESS* (télémétrie <= 4 096 o / ligne)
    Note over WK: Fin du calcul (ex. F(500B) = 40,41 GiB)
    WK->>GO: COMMIT_ITEM (SHA-256, bornes, sci61, Cassini, Merkle RFC 6962)
    Note over GO: Tirage CSPRNG de 16..32 premiers 63b<br/>(hors 42 ForbiddenPrimes, test Sinclair-7)
    GO->>WK: CHALLENGE_ITEM (liste p_1 .. p_k)
    WK->>GO: PROOF_ITEM (résidus mod p_i et Lucas)
    Note over GO: Vérifie Q128, Binet 832b, M1/M2, Pell,\nMerkle et signe Ed25519 opt-in
    WK-->>GO: DONE (purge D-08 : 0 o résiduel)
    GO-->>WASM: TitanCert v1.1/v1.2 (<= 4 096 o / 6 144 o pair)
    WASM->>WASM: VerifyCertJSON / CompareCertsJSON\nou File.slice() 16 MiB RAM O(1)
```

### 13.4.2. Contrats binaires, oracles mathématiques et vérificateur `titancert-wasm`

| Artefact / Oracle | Paramètres exacts (`[VÉRIFIÉ]`) | Rôle et propriété de sécurité |
|---|---|---|
| **Trames `"FIBC"` v1 & `"LUCC"` v1** | En-tête fixe `24 o` LE (`magic[4]`, `version = 1`, `n u64`, `bitlen u64 <= 2^61`) + `L = ⌈bitlen/64⌉` limbes (`8L` o) | `FIBC` : `bitlen == 0 ⇔ n == 0` ; `LUCC` : `bitlen >= 1`. Tampon streaming `256 KiB` (`CPU/`). Frontières `BoundaryLimbWindow = 8` (`FIBTITAN-BOUNDARY-V1` / `FIBTITAN-LUCAS-BOUNDARY-V1`). |
| **`ForbiddenPrimes` (`42`) & Sinclair-7** | Exclut `P1`, `P2`, `P3`, `M1`, `M2`, `1000000007`, etc. ; `sinclair7Bases = {2, 325, 9375, 28178, 450775, 9780504, 1795265022}` | Empêche que les défis aléatoires ne coïncident avec les modules de calcul internes (angle mort CRT). |
| **Témoins fixes `M1`, `M2`** | `M1 = 2^63 - 25` (`0x7fffffffffffffe7`), `M2 = 2^62 - 57` (`0x3fffffffffffffc7`) | Vérifications rapides d'étape (Cassini mod `M1`, reprise checkpoint `fibtitan-ckpt-v1`). |
| **`ExactBitlen` / `ExactBitlenLucas` Q128** | Virgule fixe 128 bits (`log2PhiHi = 0xb1b9d68a8e53425d`, `fracHalfLog2FiveHi = 0x2934f0979a3715fc`), `0 float64` | Prouve la longueur binaire exacte jusqu'à $N = 2{,}5 \times 10^{18}$. |
| **Binet `832` bits & identité de Pell** | `binetPrec = 832` bits (`VerifyTopLimbsBinet`) ; `CheckPellIdentityMod` : $L(N)^2 - 5F(N)^2 \equiv 4(-1)^N \pmod{p_i}$ | Verrouille les limbes de tête sans recalcul et lie cryptographiquement $L(N)$ à $F(N)$. |
| **Merkle RFC 6962 (`16 MiB`)** | Blocs puissance de `2` dans `[1 MiB, 64 MiB]`, défaut `16 MiB`, domaines `FIBTITAN-MERKLE-{LEAF,NODE}-V1`, promotion droite | Résistant à CVE-2012-2459 ; calcul en streaming $O(1)$ RAM (`[64][32]byte`). |
| **`TitanCert v1 / v1.1 / v1.2` + Ed25519** | `37` champs JSON stricts (`<= 4 096 o`, `<= 6 144 o` en `v1.2 pair`, lecture max `64 KiB`), `FIBTITAN-SIG-V1 \|\| pubkey(32 o) \|\| cert_sha256(32 o)` | Attestation portable et vérifiable sans Internet ; clé privée POSIX `0600`. |
| **`titancert-wasm` (`GPU/web/verifier/`)** | `GOOS=js GOARCH=wasm`, `0` CDN, `0 package.json`, `STREAM_CHUNK_BYTES = 16 MiB` (`File.slice()`), `maxTrackedMerkleLeaves = 4096` | *Analogie du train de `40 GiB` inspecté wagon par wagon* : vérifie en navigateur hors-ligne avec **`16 MiB` de RAM $O(1)$** et entiers `uint64` encodés en chaînes décimales (`0` perte IEEE-754). |

### 13.4.3. Portée exacte des preuves formelles (`formal/`)

Pour conserver une honnêteté épistémique complète, il faut distinguer **ce qui est prouvé formellement par AST** de ce qui est vérifié par tests et contrats croisés :

- **Z3 SMT `QF_BV` (`55` obligations `(check-sat)` / `(check-sat-using qfbv)` dans `4` fichiers `.smt2`)** : `ntt_arith.smt2` (`23`), `garner_192.smt2` (`18`), `memory_sat.smt2` (`10`), `oracle_bitlen.smt2` (`4`). Le verrou `formal/smt/ast_lock.json` (`gen_smt.go`) lie exclusivement **`8` fichiers Go de `CPU/internal/`** (`ntt_primes.go`, `ntt_ref.go`, `ntt_3p64.go`, `budget.go`, `gc_control.go`, `types.go`, `oracle.go`, `format.go`). Aucun fichier source de `GPU/` n'est directement verrouillé par `ast_lock.json` ; la cohérence des constantes partagées (`P1..P3`, Garner 192b, Q128, `MaxBitlen`) est garantie par la Règle 7 de `scripts/verify_docs.go` et `GoldenVectorsAligned`.
- **TLA+ / TLC** : [`GCController.tla`](../../formal/tla/GCController.tla) couvre `CPU/internal/fib/gc_control.go` (+ témoin négatif `SharedBug`) ; [`CockpitScheduler.tla`](../../formal/tla/CockpitScheduler.tla) modélise l'exclusion mutuelle du sémaphore `gpuLocalSem` (`<= 1` job GPU local concurrent) ; `ProcessSupervision.tla` couvre la supervision `Cockpit/`/WSL.
- **Tests property-based & fuzzing** : `rapid` (`CPU/internal/fib/property_test.go`, `merkle_rapid_test.go`) et fuzzing natif Go (`CPU/` `10`, `GPU/` `3` cibles).

---

## 13.5. Comparaison synthétique `CPU/` vs `GPU/` et guide de choix opérationnel

**Synthèse opérationnelle.** `CPU/` et `GPU/` ne sont pas redondants : ils forment une paire **complémentaire de vérification croisée** où deux piles technologiques indépendantes (Go + Plan 9 ASM `5-smooth` contre C++20/CUDA `15-smooth` + Toom-Cook NVMe) doivent converger sur exactement le même `SHA-256`.

| Dimension | `CPU/` — *FibCalc* `v6.0.0` | `GPU/` — *FibTitan* |
|---|---|---|
| **Langages & dépendances** | Go `1.26.1` + `61` noyaux Plan 9 ASM (`0 zmm`), `3` deps Go directes (`x/sync`, `x/sys`, `rapid` test), `0 unsafe` | Go `1.26.1` `0-dep` + workers C++20 / CUDA C++20 (`0` lib externe, `--cudart static`, `0 zmm`), `unsafe` confiné à `probe_windows.go` (`3` appels Win32) |
| **DAG bijectif (`arch_test.go`)** | **`9/7`** (`2` feuilles pures) | **`11/13/4`** (`4` feuilles pures) |
| **Algorithmes majeurs** | `fast` (Takahashi), `matrix` (`FibSym` + Strassen-Winograd), `all` (croisé) ; Karatsuba → Fermat `704` → NTT `5-smooth` (Direct/Compact) | `R0` `uint64`, `R1` `inproc` + `Milestone DAG`, `R2` NTT `15-smooth` (`12` kernels CUDA `0` spill `300/300` / CPU), `R3` Toom-Cook `{6..2}` + `SB2x2`/`SB3x3` |
| **Modes mémoire & disque** | `100 %` RAM (`Arena ~2,66×`, `Bump`, `LRU 64 MiB`, `GCController`), Compact dès `-memory-limit < 48 GiB` | RAM (`ooc-toom-ram` sous `RAM - 6 GiB`) + **Out-of-Core NVMe** (`SlabFile` 3 étages, `THP 2 MiB`, `PUNCH_HOLE 4 MiB`, `D-08` `0 o`, `--resume`) |
| **Chiffres `[MESURÉ]` clés** | `F(10B)` **`7,374 s`** (`9,98 GiB`) · `F(100B)` Direct **`104,375 s`** (`40,51 GiB`) / Compact **`130,519 s`** (`28,34 GiB`) | `F(10B)` **`2,03 s`** (`1,87 GiB`) · `pair(10B)` **`2,72 s`** · `F(100B)` **`22,43–23,91 s`** (`21,80 GiB`) · `F(500B)` **`25 min 33,7 s`** (`80,82 GiB` pic, **`0 o`** résiduel) |
| **Portée des preuves formelles** | Directe : `8` fichiers verrouillés dans `ast_lock.json` (`55` obligations Z3 `QF_BV`) + `GCController.tla` | Indirecte (constantes alignées par `verify_docs.go` Règle 7 & `GoldenVectorsAligned`) + `gpuLocalSem` dans `CockpitScheduler.tla` |
| **Meilleur usage recommandé** | Audits indépendants Go pur/ASM, machines sans GPU NVIDIA, démonstration formelle directe, `F(100B)` sous `32 GiB` RAM (Compact) | Vitesse maximale `>= 10B`, `pair` natif `v1.2`, campagnes OOC `>= 250B` (`F(500B)` `[MESURÉ]`, Profils A/B `[PROJETÉ]`), vérification client `titancert-wasm` |

```mermaid
flowchart TD
    Q1{"Besoin d'une valeur <= 10^8\nou d'une liste <= 100 000 cibles ?"}
    Q1 -->|"Oui"| A1["fibtitan R0/R1 (inproc < 1 s)\nou fibcalc -algo all (audit croisé)"]
    Q1 -->|"Non (> 50M)"| Q2{"GPU NVIDIA sm_80..sm_120\nou NVMe OOC disponible ?"}
    Q2 -->|"Non (CPU uniquement)"| Q3{"RAM <= 32 GiB\npour F(100B) ?"}
    Q3 -->|"Oui"| A2["fibcalc -memory-limit 44G\n(Compact : 28,34 GiB, 130,5 s)"]
    Q3 -->|"Non"| A3["fibcalc Direct / -pgo=auto\n(F(100B) : 40,51 GiB, 104,4 s)"]
    Q2 -->|"Oui"| Q4{"Tient en RAM - 6 GiB\n(ex. <= ~241B sur 50,98 GiB) ?"}
    Q4 -->|"Oui"| A4["fibtitan --engine cuda\n(R2 <= 37B ou R3 ooc-toom-ram)\nEx. F(100B) : 22,43-23,91 s"]
    Q4 -->|"Non (>= 250B)"| A5["fibtitan OOC NVMe (--resume)\nF(500B) [MESURÉ] 25m33s\nProfil A (<= 2,42T) / B (<= 4,39T) [PROJETÉ]"]
```

> **Encadré d'honnêteté épistémique — Nuances et écarts mineurs relevés entre docs historiques et code (`[VÉRIFIÉ]`)** :
> 1. **Corps historiques `CPU/ADR-0017` et `ADR-0018`** : certains passages historiques citent `868 MiB`, `23/48` DAG ou `9` noyaux `arith` ; le code `v6.0.0` réel fait foi (`1 536 MiB`, DAG `9/7`, `11` noyaux `arith_amd64.s` / `10` `arith_arm64.s` = **`61`** total, `EngineConfig.ForcePureGo`, et **`68,92 GiB`** exacts à `200B` contre `68,91` arrondi dans l'addendum).
> 2. **`EstimateMemory(100B)` (`37,51 GiB`) < pic Direct mesuré (`40,511 GiB`)** : comportement intentionnel (`ADR-0017` D4) pour permettre à `-memory-limit < 48 GiB` de déclencher le mode Compact (`28,335 GiB`).
> 3. **Version Go de mesure vs directive `go.mod`** : les `go.mod` ciblent `go 1.26.1` ; les mesures de référence de `PERFORMANCE.md` ont été exécutées sur la toolchain station `go 1.27.5`.
> 4. **Commentaire `GPU-Garner` et plafonds WDDM** : un commentaire dans `cuda_leaf_15smooth.cuh:66` évoque `~26 ms`, alors que la mesure réelle est **`19,35 ms`** `[MESURÉ]` ; le budget CUDA plafonne à `12,25 GiB` (`12 544 MiB`), le test matériel vérifie `<= 12,5 GiB`, et la mesure réelle atteint `12 295 MiB`.
> 5. **Calibration `CalibrateGPULeafLimbs` Go vs CUDA (`< 14 GiB` VRAM)** : `GPU/internal/sysinfo/plan.go` démarre au palier `<= 20 GiB → 1,50 GiB`, tandis que `cuda_leaf_15smooth.cuh` prévoit aussi `0,25 GiB` (`< 8 GiB`) et `0,75 GiB` (`8–13 GiB`) avec des seuils IEC abaissés ; sur un GPU de moins de `14 GiB`, l'estimation Go sur-évalue donc la feuille par rapport au worker CUDA.
> 6. **Drapeau `-mno-avx512f`** : explicite dans `GPU/engines/cuda/Makefile`, absent de `GPU/engines/cpu/Makefile` (qui demeure garanti `0 zmm` par le contrôle post-compilation `objdump -d`).

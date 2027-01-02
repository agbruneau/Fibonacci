# 13. Moteurs de Calcul Fibonacci (`CPU/` & `GPU/`) — Architecture Détaillée et Vulgarisation

> **Chapitre 13 du Dossier d'Architecture de Solution (DAS 2027)** · **Solution** : Plateforme `Fib` ([`agbruneau/Fibonacci`](../../README.md), modules Go `github.com/agbruneau/Fib/*`) · **Socle normatif** : [`00-gouvernance.md`](00-gouvernance.md), [`03-applicatif-c4.md`](03-applicatif-c4.md), [`04-interoperabilite.md`](04-interoperabilite.md), [`05-donnees.md`](05-donnees.md), [`10-verification-derive.md`](10-verification-derive.md), [`11-adr-compromis.md`](11-adr-compromis.md), [`annexes/A1-glossaire.md`](annexes/A1-glossaire.md), [`annexes/A2-tracabilite.md`](annexes/A2-tracabilite.md), [`annexes/A4-references.md`](annexes/A4-references.md) et [`Docs/SAD.md`](../SAD.md) v`3.0.0`.
> **En un coup d'œil** : Ce chapitre explique **comment fonctionnent réellement** les deux moteurs de calcul de la plateforme `Fib` — **`CPU/` (*FibCalc* `v6.0.0`)** et **`GPU/` (*FibTitan*)** — en combinant une vulgarisation accessible (analogies concrètes, exemple pas-à-pas sur $F(13)$ et exemple jouet CRT de Garner) et la référence technique exacte vérifiée dans le code source (seuils, nombres premiers 64 bits, noyaux ASM/CUDA, Out-of-Core NVMe, protocole `Commit-Then-Challenge` et portée des preuves formelles). Aucune nouvelle sentinelle ni dérogation n'est introduite ici.

> **Parcours de lecture recommandé** — **Décideur / Architecte** : sections [13.1](#131-vulgarisation--le-défi-de-fibonacci-à-léchelle-des-milliards-de-bits) et [13.5](#135-comparaison-synthétique-cpu-vs-gpu-guide-de-choix-et-faq) (enjeux, comparatif, arbre de décision, FAQ). **Ingénieur calcul / HPC** : sections [13.2](#132-moteur-cpu--fibcalc-v600--du-code-go-pur-au-silicium-asm) et [13.3](#133-moteur-gpu--fibtitan--du-registre-64-bits-à-lout-of-core-nvme) (seuils, noyaux ASM/CUDA, `SlabFile`, cycle Out-of-Core, profils A/B). **Auditeur sécurité / vérification formelle** : section [13.4](#134-preuve-cryptographique-formats-binaires-et-vérification-croisée) et encadré d'honnêteté épistémique en [13.5](#135-comparaison-synthétique-cpu-vs-gpu-guide-de-choix-et-faq).

---

## 13.1. Vulgarisation : le défi de Fibonacci à l'échelle des milliards de bits

**Synthèse pédagogique.** Calculer $F(10) = 55$ prend une fraction de microseconde sur une calculatrice. Calculer $F(500\,000\,000\,000)$ — un nombre de **347 milliards de bits** (40,41 GiB en binaire pur) — exige de contourner deux murs physiques : le temps de calcul de la récurrence naïve et la valeur exponentielle (et la taille binaire linéaire en dizaines de gigaoctets) des entiers produits. Cette section explique les quatre idées mathématiques et informatiques qui rendent cet exploit possible sur un ordinateur personnel.

### 13.1.1. Pourquoi la récurrence naïve échoue et combien pèse $F(N)$

La définition scolaire $F(k+2) = F(k+1) + F(k)$ suppose d'exécuter $N$ additions séquentielles. À $N = 10^{11}$ (`100B`), même à un milliard d'additions par seconde, il faudrait près de deux minutes (**1 min 40 s**, soit 100 s) juste pour compter jusqu'à $N$ — sans parler du coût des additions sur des nombres de plusieurs dizaines de gigaoctets, qui grimpe en $O(N^2)$ (plusieurs années de calcul sur une grappe de serveurs).

La taille binaire de $F(N)$ croît linéairement avec $N$ selon le nombre d'or $\varphi = \frac{1+\sqrt{5}}{2}$ :

$$\text{bitlen}(F(N)) \approx N \cdot \log_2(\varphi) \approx 0{,}6942419136306174 \cdot N \text{ bits}$$

| Indice $N$ | Longueur binaire exacte ou approx. | Taille brute (`8L` o) | Échelle concrète |
|---:|---:|---:|---|
| $13$ | 8 bits | 8 o (1 [limbe](annexes/A1-glossaire.md)) | $F(13) = 233$ — tient dans un seul octet |
| $1\,000\,000$ (`1M`) | **694 241** bits | 86 784 o (84,75 KiB) | Un court document texte |
| $100\,000\,000$ (`100M`) | ~69,4 Mbits | ~8,3 MiB | Une photo haute résolution non compressée |
| $10\,000\,000\,000$ (`10B`) | ~6,94 Gbits | ~828 MiB | Un film compressé en définition standard |
| $100\,000\,000\,000$ (`100B`) | ~69,4 Gbits | ~8,08 GiB | Un jeu vidéo complet de taille moyenne |
| $500\,000\,000\,000$ (`500B`) | 347,1 Gbits | 40,41 GiB | Près d'un disque Blu-ray double couche |
| $1\,000\,000\,000\,000$ (`1T`) | 694,2 Gbits | 80,82 GiB | Près de deux disques Blu-ray double couche |
| $2{,}5 \times 10^{18}$ (borne `Fib`) | $\approx 1{,}74 \times 10^{18}$ bits ($\le 2^{61}$) | ≈ 192,7 Pio (217,0 Po) | Limite `Fib` (`MaxBitlen = 2^61` = 256 Pio / 288,2 Po) |

### 13.1.2. *Fast Doubling* de Takahashi : l'exemple exact pas-à-pas pour $F(13)$

Au lieu d'avancer d'un pas à la fois ($1, 2, 3, \dots, N$), le ***Fast Doubling*** double l'indice à chaque étape en lisant les bits de $N$ du plus fort au plus faible. Pour atteindre $N = 10^{11}$, il suffit de **$\lceil \log_2(10^{11}) \rceil = 37$ bits** au lieu de cent milliards d'itérations — et en pratique, `advanceUint64Prefix` absorbe les 6 bits de poids fort ($k \le 92$, soit jusqu'à `46`) directement en registres `uint64`, ne laissant que **31 étapes multi-limbes**.

La variante de **Takahashi** utilisée dans `CPU/` et `GPU/` (`R1`) maintient l'état $(a, c) = (F(k), F(k-1))$ avec le signe alterné $\delta = 2(-1)^k$ (`+2` si $k$ pair, `-2` si $k$ impair). À chaque bit **intérieur**, seulement **deux carrés** ($s_a = a^2$, $s_c = c^2$) suffisent pour obtenir trois valeurs consécutives :

$$F(2k-1) = s_a + s_c \qquad F(2k) = 3s_a - 2s_c + \delta \qquad F(2k+1) = 4s_a - s_c + \delta$$

Si le bit lu vaut `0`, on garde $(F(2k), F(2k-1))$ ; s'il vaut `1`, on garde $(F(2k+1), F(2k))$. Au **dernier bit** (`i = 0`), la formule finale n'effectue qu'un **seul produit** pour `fib` (un seul carré si $N$ pair pour `lucas`, un seul produit si $N$ impair pour `lucas`, ou deux carrés partagés pour `pair`).

**Trace exacte pour $N = 13$ (`1101₂`, 4 bits `i = 3..0`)**, départ $k = 0$, $(a, c) = (F(0), F(-1)) = (0, 1)$ :

| Étape | Bit lu | État entrée $(k, a, c)$ | Signe $\delta = 2(-1)^k$ | Carrés $(s_a, s_c)$ | Calculs Takahashi | Nouvel état $(k', F(k'), F(k'-1))$ |
|---:|---:|---|---:|---|---|---|
| `i = 3` | **`1`** | `k = 0`, `(0, 1)` | `+2` | `(0, 1)` | $F(1) = 4\cdot 0 - 1 + 2 = 1$ ; $F(0) = 3\cdot 0 - 2\cdot 1 + 2 = 0$ | **`k = 1`, `(1, 0)`** |
| `i = 2` | **`1`** | `k = 1`, `(1, 0)` | `-2` | `(1, 0)` | $F(3) = 4\cdot 1 - 0 - 2 = 2$ ; $F(2) = 3\cdot 1 - 2\cdot 0 - 2 = 1$ | **`k = 3`, `(2, 1)`** |
| `i = 1` | **`0`** | `k = 3`, `(2, 1)` | `-2` | `(4, 1)` | $F(6) = 3\cdot 4 - 2\cdot 1 - 2 = 8$ ; $F(5) = 4 + 1 = 5$ | **`k = 6`, `(8, 5)`** |
| `i = 0` *(finale)* | **`1`** | `k = 6`, `(8, 5)` | `+2` | *1 seul produit* | $(2a - c)(2a + c) + \delta = (16 - 5)(16 + 5) + 2 = 11 \times 21 + 2$ | **$F(13) = 233$** |

**Bonus `pair` ($F(13)$ et $L(13)$)** : depuis les deux carrés du dernier état $(s_a, s_c) = (8^2, 5^2) = (64, 25)$ et $\delta = +2$, une seule passe linéaire livre aussi le nombre de Lucas : $L(13) = 10 s_a - 5 s_c + 3\delta = 640 - 125 + 6 = 521$ (vérification par l'identité de Pell : $521^2 - 5 \cdot 233^2 = 271\,441 - 271\,445 = -4 = 4(-1)^{13}$).

### 13.1.3. L'échelle des multiplications et pourquoi la base 10 est bannie

En *Fast Doubling*, la dernière étape représente à elle seule environ la moitié du temps total : toute la performance dépend donc de la vitesse de multiplication de deux grands entiers. Les deux pistes (`CPU/` et `GPU/`) adaptent dynamiquement leur algorithme selon la taille des nombres, sans passer par les mêmes paliers intermédiaires : `CPU/` enchaîne École → Karatsuba → Fermat FFT → NTT `5-smooth`, tandis que `GPU/` saute Fermat FFT pour passer directement à la feuille NTT `15-smooth` puis au découpage Toom-Cook `{6..2}` (en RAM puis sur NVMe).

```mermaid
flowchart TB
    IN(["Opérandes en limbes uint64<br/>Base 2^64 · zéro base 10 (NoBase10Residuals)"])

    subgraph S_CPU["Piste CPU/ — FibCalc v6.0.0 (100 % RAM)"]
        direction TB
        C1["Palier 1a · École (basicMul / basicSqr)<br/>Mul &lt; 40 · Carré &lt; 12 (Sqr 12..80)<br/>Calcul mental · O(n²)"]
        C2["Palier 1b · Karatsuba<br/>Mul ≥ 40 · Carré &gt; 80 limbes<br/>Cahier plié en deux · O(n^1,585)"]
        C3["Palier 2 · Fermat FFT<br/>&gt; 220 000 bits · récursif &gt; 704 limbes<br/>Accordeur · O(n log n log log n)"]
        C4["Palier 3 · NTT 3×64 (5-smooth) + Garner<br/>≥ 192 Mi limbes (1 536 MiB)<br/>3 traducteurs 64 b · O(n log n) exact"]
        C1 --> C2 --> C3 --> C4
    end

    subgraph S_GPU["Piste GPU/ — FibTitan (VRAM → RAM → NVMe)"]
        direction TB
        G1["R0 / R1 · Registres &amp; inproc Go<br/>N ≤ 93 (uint64) · N ≤ 50M (Takahashi)<br/>R0 &lt; 1 ms · R1 inproc (0 subprocess)"]
        G2["R2 · Feuille NTT 3×64 (15-smooth) + Garner<br/>≥ 65 536 limbes → B_leaf_GPU (1,50 GiB)<br/>12 kernels CUDA 0-spill · O(n log n) exact"]
        G3["R3 RAM · Toom-Cook {6..2} (ooc-toom-ram)<br/>parentLimbs &gt; B_leaf_GPU et ≤ RAM − 6 GiB<br/>F(100B) = 22,43–23,91 s · 0 o disque"]
        G4["R3 NVMe · Toom-Cook + SB2x2 / SB3x3<br/>Dépasse RAM − 6 GiB · tiroirs SlabFile<br/>PUNCH_HOLE 4 MiB · D-08 (0 o résiduel)"]
        G1 --> G2 --> G3 --> G4
    end

    IN -->|"Go pur + ASM"| S_CPU
    IN -->|"C++20 / CUDA"| S_GPU

    classDef entry fill:#f1f5f9,stroke:#334155,color:#0f172a,stroke-width:1.5px
    classDef cpu fill:#e0f2fe,stroke:#0284c7,color:#0f172a
    classDef ntt fill:#ccfbf1,stroke:#0d9488,color:#0f172a,stroke-width:1.5px
    classDef fast fill:#d1fae5,stroke:#059669,color:#0f172a
    classDef ooc fill:#fff7ed,stroke:#c2410c,color:#0f172a,stroke-width:1.5px
    class IN entry
    class C1,C2,C3 cpu
    class C4,G2 ntt
    class G1 fast
    class G3,G4 ooc
```

| Étage algorithmique | Analogie pédagogique | Principe clé | Complexité |
|---|---|---|---|
| **École (`basicMul` / `basicSqr`)** | **Calcul mental et feuille quadrillée** | Multiplie chaque chiffre par chaque autre ; quasi imbattable quand les nombres tiennent dans le cache L1 du processeur. | $O(n^2)$ |
| **Karatsuba** | **Cahier plié en deux colonnes** | Découpe chaque nombre en deux moitiés et remplace 4 multiplications par 3 grâce à une soustraction maligne. | $O(n^{1{,}585})$ |
| **Toom-Cook `{2..6}`** | **Puzzle géant sur une petite table** | Généralise Karatsuba en $k$ morceaux (évalués en des points simples, multipliés séparément, puis interpolés) ; sert aussi bien en RAM (`ooc-toom-ram`) que sur disque NVMe (`GPU/` $\mathcal{R}_3$). | $O(n^{\log_k(2k-1)})$ |
| **Fermat FFT** | **Accordeur acoustique** | Convertit les entiers en ondes (transformée de Fourier rapide mod $2^m+1$, Schönhage–Strassen), multiplie fréquence par fréquence, puis recompose le nombre. | $O(n \log n \log \log n)$ |
| **NTT `3×64` + CRT Garner** | **Trois traducteurs en 64 bits** | Effectue la FFT en arithmétique *exacte* (sans virgule flottante) modulo 3 nombres premiers de 64 bits, puis fusionne leurs 3 réponses en un résultat exact de 192 bits par le théorème des restes chinois. | $O(n \log n)$ exact |

**Pourquoi la plateforme bannit la base 10 (`NoBase10Residuals`).** Nos ordinateurs manipulent nativement des mots de 64 bits (**[limbes](annexes/A1-glossaire.md)** `uint64`, base $2^{64}$). Convertir un entier de 40,41 GiB ($F(500\text{B})$) en chaîne décimale de 104,5 milliards de chiffres coûterait une quantité prohibitive de divisions et casserait les performances et la mémoire. `Fib` conserve donc les résultats exclusivement en limbes binaires ([`"FIBC"` / `"LUCC"` v1](annexes/A1-glossaire.md)) et affiche un aperçu humain sans aucun flottant `float64` grâce à **`sci61`** (jusqu'à 34 chiffres significatifs exacts : étage 1 en $O(1)$ temps et 0 allocation sur pile par intervalles 768 bits, avec repli étage 2 exact via `math/big` dans `internal/fibc/sci_fallback.go` uniquement si chevauchement de décade ou d'arrondi ; ex. $F(500\text{B}) \approx$ `4.363971e+104493820124`).

---

## 13.2. Moteur `CPU/` — *FibCalc* `v6.0.0` : du code Go pur au silicium ASM

**Synthèse architecturale.** [`CPU/`](../../CPU/docs/ARCH.md) est un calculateur autonome en RAM réécrit en Go natif `[]uint64` sans état global métier ([`ADR-0019`](../../CPU/docs/adr/0019-native-uint64-stateless-rewrite.md), `0 unsafe`, `0 //go:linkname`, `0 //nolint`, `0 #nosec`, `0 runtime.ReadMemStats`, 3 dépendances Go directes : `x/sync`, `x/sys`, et `rapid` pour les tests). Son graphe d'imports `9/7` (9 paquets, 7 arêtes internes directes, feuilles pures `internal/arith` et `internal/fibc`) est verrouillé par bijection AST dans `CPU/internal/arch_test.go`. **DCD détaillés** : [`FAST_DOUBLING.md`](../../CPU/docs/algorithms/FAST_DOUBLING.md) · [`MATRIX.md`](../../CPU/docs/algorithms/MATRIX.md) · [`FFT.md`](../../CPU/docs/algorithms/FFT.md) · [`BIGFFT.md`](../../CPU/docs/algorithms/BIGFFT.md) · [`COMPARISON.md`](../../CPU/docs/algorithms/COMPARISON.md) · [`PERFORMANCE.md`](../../CPU/docs/PERFORMANCE.md).

```mermaid
flowchart TB
    CLI["cmd/fibcalc → internal/cli (default.pgo)<br/>37 drapeaux · 21 FIBCALC_* · 0 unsafe · pré-vol<br/>-algo all : fast ‖ matrix (errgroup, exit 3)"]
    CERT["internal/cert → internal/fibc (feuille)<br/>Oracle Q128 · Binet 832 b · Pell · sci61<br/>FIBC/LUCC · Merkle · TitanCert v1/v1.1/v1.2"]
    FIB["internal/fib · Runner · Arena (~2,66×)<br/>GCController monotone (GOGC=-1, GOMEMLIMIT)<br/>budget.go (coude 1 536 MiB)"]

    CLI -->|"Calculate / Stream*"| FIB
    CLI -->|"Certifier / Vérifier"| CERT

    FAST["fast : Takahashi<br/>2 carrés / bit intérieur<br/>1 produit final"]
    MAT["matrix : FibSym<br/>3 prod. · carré : 2 carrés<br/>Strassen-Winograd · LocalFFTCache"]

    FIB --> FAST
    FIB --> MAT

    ARITH["internal/arith (feuille · Engine sans état)<br/>Bump O(1) (4 paliers) · cache LRU 64 MiB (18 entrées)<br/>nttMaybeGC : pool / GC / FreeOSMemory"]

    FAST --> ARITH
    MAT --> ARITH

    T1["Palier 1 · École &amp; Karatsuba<br/>basicMul (&lt; 40) · basicSqr (12..80)<br/>karatsubaTile (≥ 40) / Sqr (&gt; 80)"]
    T2["Palier 2 · Fermat FFT<br/>&gt; 220 000 bits<br/>récursif négacyclique &gt; 704 limbes"]
    T3["Palier 3 · NTT 3×64 5-smooth<br/>≥ 192 Mi limbes (1 536 MiB)<br/>Direct vs Compact (&lt; 48 GiB)"]

    ARITH --> T1
    ARITH --> T2
    ARITH --> T3

    ASM1["arith_*.s · 11 amd64 / 10 arm64<br/>10 base tout amd64 + addMulVVWBMI2<br/>0 zmm · repli purego"]
    ASM2["ntt_*.s · 20 amd64 BMI2/ADX + 20 arm64<br/>DIF/DIT, pointwise, Garner 192 b<br/>0 zmm · repli purego"]

    T1 --> ASM1
    T2 --> ASM1
    T3 --> ASM1
    T3 --> ASM2

    classDef cli fill:#f1f5f9,stroke:#334155,color:#0f172a,stroke-width:1.5px
    classDef cert fill:#d1fae5,stroke:#059669,color:#0f172a
    classDef fib fill:#e0f2fe,stroke:#0284c7,color:#0f172a
    classDef arith fill:#fff7ed,stroke:#c2410c,color:#0f172a
    classDef asm fill:#ccfbf1,stroke:#0d9488,color:#0f172a,stroke-width:1.5px
    class CLI cli
    class CERT cert
    class FIB,FAST,MAT fib
    class ARITH,T1,T2,T3 arith
    class ASM1,ASM2 asm
```

### 13.2.1. Algorithmes `fast`, `matrix`, `all` et seuils de bascule vérifiés

En plus du *Fast Doubling* (`-algo fast`), `CPU/` embarque un second moteur mathématiquement indépendant (`-algo matrix`) fondé sur les puissances de la matrice symétrique de Fibonacci $Q = \begin{pmatrix} 1 & 1 \\ 1 & 0 \end{pmatrix}$ (`FibSym`, exploitant $b = c$ et $a - d = b$) : `multiplyMatrixFibSymmetric` n'exécute que **3 produits** (`p1 = a1*a2`, `p2 = b1*b2`, `p3 = d1*d2`), `squareFibPowerMatrix` seulement **2 carrés**, et `multiplyFinalMatrixEntry` **2 produits** en mode `fib` (sans produit supplémentaire pour `lucas` via $L(N) = F(N) + 2F(N-1)$). Hors structure symétrique, le repli **[Strassen-Winograd](annexes/A1-glossaire.md)** (`multiplyMatrixStrassen`) s'active au-delà de `DefaultStrassenThreshold = 1_024` bits (2 048 sur `< 4` CPU). Le cache `LocalFFTCache` (`CPU/internal/arith/fft_plan.go`, tableau pile inline de 14 entrées `localFFTCacheInlineCap = 14` avec repli dynamique `overflow []localFFTEntry` ; vues `*PolValues` retournées marquées `readOnly = true` et rejetées par `*InPlace`) accélère exclusivement `executeMatrixFFTProducts`. Par défaut, `-algo all` est orchestré dans `internal/cli` via `errgroup` pour exécuter `fast` et `matrix` en parallèle et comparer leurs résultats bit à bit (`exit 3` si divergence). *(Note : les mesures de production `F(10B)`/`F(100B)` ci-dessous sont exécutées avec `-algo fast` ; voir [`COMPARISON.md`](../../CPU/docs/algorithms/COMPARISON.md).)*

| Étage / Mécanisme | Seuil ou constante exacte (`[VÉRIFIÉ]`) | Symbole et fichier source |
|---|---|---|
| **Préfixes `uint64` directs** | `MaxFibUint64 = 93` (`fib`), `MaxLucasUint64 = 92` (`lucas`/`pair` et intérieur) | `CPU/internal/fib/types.go`, `fast.go` (`advanceUint64Prefix`) |
| **Palier 1 — Multiplication** | `ny < 40` → `basicMul` ; `ny >= 40` → `karatsubaTile` | `CPU/internal/arith/karatsuba.go` (`karatsubaThreshold = 40`) |
| **Palier 1 — Carré** | `n < 12` → `basicMul` ; `12 <= n <= 80` → `basicSqr` (pile `[160]uint64`) ; `n > 80` → `karatsubaSqr` | `CPU/internal/arith/karatsuba.go` (`basicSqrThreshold`, `karatsubaSqrThreshold`) |
| **Palier 1 → 2 — Fermat FFT** | `BitLen > 220_000` bits (`-1` désactive) ; table `fftSizeThreshold` (16 entrées `[0..15]`, non nulles sur `[3..15]`, `[15] = 900 << 20`) | `CPU/internal/arith/nat.go` (`DefaultFFTThresholdBits`), `fft.go:21-25` |
| **Fermat récursif négacyclique** | Résidu `n > 704` limbes (hébergé sur `Bump`) | `CPU/internal/arith/nat.go` (`DefaultFermatRecLimbs = 704`) |
| **Palier 2 → 3 — NTT `3×64` `5-smooth`** | `combinedLimbs >= 192 << 20` (201 326 592 limbes = **1 536 MiB**, $N \approx 18\,559\,671\,542$) | `CPU/internal/arith/nat.go` (`DefaultNTTThresholdLimbs`), `engine.go:411` |
| **NTT Direct vs Compact (`N/2`)** | Compact ssi `0 < MemoryLimitBytes < 48 GiB` ; **uniquement sur `MulNTTFinal`** (`SqrNTT` et finale `pair` toujours Direct) ; repli si `half < 64` | `CPU/internal/fib/types.go` (`CompactNTTMemoryThreshold`), `fast.go:357`, `ntt_3p64.go` |
| **Parallélisme externe** | Défaut `16_384` bits (`parallelThresholdFromCPUCount(1)` retourne `0`, normalisé à `16_384` et inactif à `Workers() == 1` ; `2..16` CPU → `16_384` ; `> 16` CPU → `32_768`) ; fenêtre Fermat `(1M, 4M]` bits ; NTT jamais parallèle en externe | `CPU/internal/cli/config.go:494-502`, `internal/fib/types.go`, `fast.go:82` |
| **Combine parallèle** | `parallelCombineThresholdLimbs = 65_536`, `combineChunkLimbs = 65_536` | `CPU/internal/fib/fast_combine.go` |

### 13.2.2. Les trois nombres premiers NTT `5-smooth`, CRT Garner 192 bits et 61 noyaux ASM

Le terme **`5-smooth`** désigne les longueurs de transformée $N = r_0 \cdot 2^k$ ($r_0 \in \{1, 3, 5\}$, $k \in [10, 32]$, `nttMinLog2` / `nttMaxLog2` dans `ntt_primes.go`), tuilées en bandes de 16 colonnes (`nttColStripWidth = 16`, `nttTilePad = 8` dans `ntt_plan.go`, `nttMinParallelElem = 1 << 14` dans `ntt_4step.go`). Chaque nombre premier $P_i$ vérifie $3 \mid (P_i - 1)$ et $5 \mid (P_i - 1)$, et leur produit `P1 · P2 · P3` couvre exactement **192 bits** (`CPU/internal/arith/ntt_primes.go`). En pratique, `P1` et `P2` exploitent des réductions sans division (Goldilocks / Solinas), tandis que `P3` passe en Montgomery ($R = 2^{64}$) pour conserver la même $2$-adicité 32 et la divisibilité par 15 sans déborder 192 bits :

| Premier | Formule exacte | Valeur décimale | Hexadécimal | Racine $g_i$ | $2$-adicité | Particularité arithmétique |
|---|---|---|---|---:|---:|---|
| **`P1`** (Goldilocks) | $2^{64} - 2^{32} + 1$ | `18446744069414584321` | `0xffffffff00000001` | 7 | 32 | Réduction rapide sans division (`nttEps1 = 0x00000000ffffffff`) |
| **`P2`** (Solinas) | $2^{64} - 2^{40} + 1$ | `18446742974197923841` | `0xffffff0000000001` | 19 | 40 | `nttEps2 = 0x000000ffffffffff` |
| **`P3`** (Montgomery) | $2^{64} - 241 \cdot 2^{32} + 1$ | `18446743038622433281` | `0xffffff0f00000001` | 7 | 32 | $R = 2^{64}$, `nttP3NInv = 0xffffff0effffffff`, `nttP3R2 = 0x00d593eeffff1d20` |

**Exemple jouet CRT de Garner (reconstruire $F(13) = 233$ à partir de 2 petits premiers).** Supposons $p_1 = 17$ et $p_2 = 19$ ($p_1 \cdot p_2 = 323 > 233$). Deux traducteurs travaillant chacun modulo leur petit premier nous donnent $r_1 = 233 \bmod 17 = 12$ et $r_2 = 233 \bmod 19 = 5$. Sachant que l'inverse modulaire précalculé vaut $17^{-1} \equiv 9 \pmod{19}$ (car $17 \times 9 = 153 = 8 \times 19 + 1$), Garner calcule $x_2 = (r_2 - r_1) \cdot 9 \equiv (-7) \cdot 9 = -63 \equiv 13 \pmod{19}$, puis reconstruit exactement **$x = r_1 + x_2 \cdot p_1 = 12 + 13 \times 17 = 233$** — sans jamais manipuler un nombre plus grand que le résultat !

**Reconstruction CRT Garner 192 bits en place** : `ntt_3p64.go:13,49,94` définit `nttGarnerChunkWords = 65_536`, `propagateCarryRange` et `nttGarnerCarryInPlace`, tandis que `ntt_ref.go:416-418` fournit le noyau Go pur `garnerCarryPass1ChunkWithCarryRef` et `ntt_primes.go:34-38` les constantes. La passe 1 calcule $x_2 = (r_2 - r_1) P_1^{-1} \bmod P_2$ (`nttP1InvP2 = 0xfffffefffefeff01`), puis la passe 2 parallèle calcule $x_3 = (r_3 - (r_1 + x_2 P_1))(P_1 P_2)^{-1} \bmod P_3$ à l'aide des deux constantes Montgomery **`nttP1ModP3Mont = 0x00d4b1ffffff1e10`** ($P_1 \cdot 2^{64} \bmod P_3$) et **`nttP12InvP3Mont = 0x889abc5e67777778`** ($(P_1 P_2)^{-1} \cdot 2^{64} \bmod P_3$), et accumule $r_1 + x_2 P_1 + x_3 P_1 P_2$ (`nttP12Lo = 0xfffffeff00000001`, `nttP12Hi = 0xfffffeff00000101`) avec retenue locale `(cLo, cHi)`, suivie d'une propagation séquentielle inter-blocs (`propagateCarryRange`, rejet par défaut — *fail-closed* — si retenue résiduelle non nulle).

**Inventaire vérifié des 61 noyaux assembleur Plan 9 (`0` instruction `zmm`, zéro chute thermique AVX-512)** — *gloses : `pointwise` = produit terme à terme ; `DIF/DIT` = décimation en fréquence / en temps* :

| Architecture | Fichier arithmétique de base | Fichier NTT / Garner | Total ASM | Dispatch / Repli |
|---|---|---|---:|---|
| **`amd64`** | `internal/arith/arith_amd64.s` (**11** : `addVV`, `subVV`, `addVW`, `subVW`, `shlVU`, `shrVU`, `addMulVVW`, `mulAddVWW`, `addMulVVWBMI2`, `addSubVV`, `negVV`) | `internal/arith/ntt_amd64.s` (**20** : 6 *pointwise*, 6 *DIF/DIT* small, 6 *DIF/DIT* radix-4, 2 Garner) | **31** | 10 `arith` de base : tout `amd64` ; `addMulVVWBMI2` + 20 NTT/Garner : `cpu.X86.HasBMI2 && cpu.X86.HasADX` |
| **`arm64`** | `internal/arith/arith_arm64.s` (**10** : mêmes noyaux sans `addMulVVWBMI2`) | `internal/arith/ntt_arm64.s` (**20** : équivalents `*ARM64`) | **30** | Natif ARMv8 |
| **`purego`** | `arith_ref.go` (10 fonctions) | `ntt_ref.go` (20 fonctions + Radix-2/3/5 portables) | Repli Go pur | `-tags purego` ou `EngineConfig.ForcePureGo = true` |

**Optimisation guidée par profil (PGO)** : `CPU/cmd/fibcalc/default.pgo` (**253 372 octets** exacts, compilé automatiquement sur l'ensemble du binaire `fibcalc` par `-pgo=auto`).

### 13.2.3. Gestion mémoire déterministe et performances mesurées

Pour ne pas étouffer le ramasse-miettes Go sur des tableaux de plusieurs gigaoctets, `CPU/` fonctionne comme un **atelier à tableau blanc réutilisable** : on efface et réutilise toujours les mêmes zones mémoire plutôt que d'en demander de nouvelles à l'OS.

- **[`Arena`](annexes/A1-glossaire.md) (`internal/fib/arena.go`) & libération géante (`internal/fib/fast_state.go:138`, `fast.go:335`)** : 5 emplacements non-aliasés (slicing 3 indices `[a:b:b][:0]`) activés pour `n > 1000`, `slotLimbs = limbsNeeded/2 + limbsNeeded/32 + 512`, soit **≈ 2,66×** `limbsNeeded`. Dès la première étape *intérieure* NTT (`executeFastStepNTT`, `fast.go:335-345`), `s.bump.Discard()`, `PurgeLargePools()`, `runtime.GC()` et `debug.FreeOSMemory()` libèrent les tampons transitoires tout en conservant l'arène ; puis avant le pas final NTT (`>= 192 << 20` limbes), `releaseArenaBeforeGiantFinal` (`fast_state.go:138`) purge aussi l'arène. Par ailleurs, `MaxPooledBitLen = 50_000_000` (avec `maxArenaPoolLimbs = 50_000_000` et `maxCachedArenaLimbs = 4_000_000`) borne la rétention des états réutilisables dans `finalizeFastStateReleaseTo` (`fast_state.go`).
- **[`Bump`](annexes/A1-glossaire.md) (`internal/arith/bump.go`)** : allocateur contigu $O(1)$ (`save`/`restore`/`Reset`/`Release`) en 4 paliers (4 096, 65 536, 1 048 576, 16 777 216 limbes).
- **Cache LRU de plans NTT (`internal/arith/ntt_plan.go`)** : **64 MiB** (`DefaultNTTPlanCacheBytes`), plafonné à **18** entrées (`nttPlanCacheMaxEntries`).
- **Libération NTT graduée (`nttMaybeGC`, `ntt_3p64.go`)** : `<= 16M` limbes réutilisés dans le pool (0 GC), `(16M, 64M)` `runtime.GC()`, `>= 64M` `debug.FreeOSMemory()`.
- **`GCController` monotone (`internal/fib/gc_control.go`)** : actif en mode `auto` dès `GCAutoThreshold = 1_000_000` (`GOGC = -1`, `GOMEMLIMIT = max(3·Sys, 2·EstimateMemory(n))` mesuré par `/memory/classes/total:bytes`, sans jamais écraser un `GOMEMLIMIT` utilisateur explicite). Porte l'un des 2 seuls globaux autorisés dans `CPU/` (`gcGlobalMu`).
- **Budget deux régimes (`internal/fib/budget.go:25-72`)** : autour du coude `NTTBudgetKneeBytes = 1 536 MiB`, la base passe de `6×state + 10×fft + 2×overhead` à `max(6×knee, 1×b) + max(10×knee, 3×b) + 2×knee`, **à laquelle s'ajoutent les 3 termes fixes** `+ cacheBytes (min(48×b, 512 MiB)) + poolWarmBytes (min(114×b, 768 MiB)) + baselineBytes (10 MiB si n > 93)`. Valeurs vérifiées : `100M` = 1,29 GiB, `1B` = 2,71 GiB, `10B` = 15,81 GiB, `18,55B` = 28,25 GiB, `18,56B` = 28,26 GiB, `50B` = 28,26 GiB, `100B` = 37,51 GiB, `200B` = **68,92 GiB** exacts. **Mode Compact vs Direct** *(analogie : démonter un canapé en deux moitiés pour passer par une porte plus étroite)* : à `100B`, le mode Compact plafonne le pic à 28,335 GiB contre 40,511 GiB en Direct (+25 % de temps).

**Chiffres `[MESURÉ]`** (Intel Core Ultra 9 275HX, 24 threads, 63,38 GiB DDR5, `go1.27.5`, [`CPU/docs/PERFORMANCE.md`](../../CPU/docs/PERFORMANCE.md)) :

| Mesure (`CPU/`) | Résultat `[MESURÉ]` | Détails / `gc_cycles` / Significativité / `SHA-256[:12]` |
|---|---|---|
| **Gains v5 → `v6.0.0`** (ABBA `n = 8`) | `BenchmarkFibonacci` **`-6,37 %`** (`-12,92 %` allocs) · `BenchmarkNTT` **`-22,97 %`** (`-94,57 %` allocs) | `FastDoubling/1M` : 1,433 ms (**`-35,54 %`**, `p = 0,005`) ; `10M` : 11,74 ms (`~`, `p = 0,505`) ; `100M` : 73,73 ms (**`-11,16 %`**, `p = 0,001`) ; `MatrixExp` : `1M` 4,264 ms (`~`), `10M` 23,43 ms (`~`), `100M` 201,1 ms (`-4,34 %`, `p = 0,050`). Note : `FastDoubling/100K` (145,7 µs, `~ p = 0,878`) présentait une gigue de `±49–58 %` sous `-benchtime=3x` (corrigé en `-count=8 -benchtime=500ms`). |
| **Gains ASM BMI2/ADX & PGO** | **`-56,75 %`** (2,31×) isolé sur `20/20` noyaux (`GarnerCarryPass1Chunk` `-63,76 %`) · **`-29,73 %`** `BenchmarkNTT` · PGO **`-2,59 %`** | `ADR-0018` comparait BMI2/ADX aux fonctions de référence Go pur `ntt_*Ref` via le crochet runtime `nttDispatchOverride` (remplacé en `v6.0.0` par `EngineConfig.ForcePureGo`) ; PGO comparé à `-pgo=off` (ABBA `n = 8`, [`ADR-0018`](../../CPU/docs/adr/0018-ntt-asm-amd64-arm64.md)). |
| **`F(1B)`** *(Fermat, pré-PGO)* | **0,695 s** · RAM 1,651 GiB (`gc = 0`) | `c084099bdc04` |
| **`F(10B)`** *(Fermat, pré-PGO)* | **7,374 s** · RAM 9,977 GiB (`gc = 0`) | `725499faec5b` (parité 64/64 avec `GPU/`) |
| **`F(50B)`** *(NTT Direct, post-PGO)* | **50,710 s** · RAM 20,229 GiB (`gc` : `—` non consigné) | `684aaf382834` (`nttMaybeGC` actif) |
| **`F(100B)`** *(NTT Direct, post-PGO)* | **104,375 s** · RAM 40,511 GiB (`gc` : `—` non consigné) | `a958718e6c54` (parité 64/64 avec `GPU/`) |
| **`F(100B)`** *(NTT Compact `-memory-limit 44G`, post-PGO)* | **130,519 s** · RAM **28,335 GiB** (`gc` : `—` non consigné) | `a958718e6c54` (`-30 %` de RAM pour `+25 %` de durée) |

> **En bref (`CPU/`)** — Utilisez `-algo all` (défaut) pour les audits croisés indépendants (`fast` ∥ `matrix`), laissez le mode Direct par défaut sur machine `>= 48 GiB` de RAM pour la vitesse maximale, et activez `-memory-limit 44G` (mode Compact) pour certifier `F(100B)` sous 32 GiB de RAM.

---

## 13.3. Moteur `GPU/` — *FibTitan* : du registre 64 bits à l'Out-of-Core NVMe

**Synthèse architecturale.** [`GPU/`](../../GPU/docs/ARCH.md) adopte une **séparation bicéphale stricte** ([`ADR-0001`](../../GPU/docs/adr/0001-architecture-fibtitan.md)) : d'un côté un **orchestrateur Go `1.26.1` `0-dep`** (`0 go.sum`, `0 package.json`, DAG **`11/13/4`**, `unsafe` confiné aux 3 appels Win32 `kernel32.dll` de `GPU/internal/sysinfo/probe_windows.go`) qui planifie, vérifie et scelle les preuves ; de l'autre, **deux workers natifs C++20 / CUDA C++20 sans aucune bibliothèque externe** (`readelf -d` interdit `libcudart`, `libcufft`, `libgmp`, `libzstd`, `libcrypto`, `libssl`, `liburing`, `libaio.so`) : `fibtitan-cpu` (`-march=x86-64-v3`/`armv8.2-a`, `0 zmm`, **[`SHA-NI`](annexes/A1-glossaire.md) 4,34 Go/s** `[MESURÉ]`, NTT 24T **9,85×** `[MESURÉ]`) et `fibtitan-cuda` (`--cudart static`, `-mno-avx512f`, `sm_80..sm_120` + PTX `compute_120`). **DCD détaillés** : [`ARCH.md`](../../GPU/docs/ARCH.md) · [`PERFORMANCE.md`](../../GPU/docs/PERFORMANCE.md) · [`PORTABILITY.md`](../../GPU/docs/PORTABILITY.md) · [`NTT_15SMOOTH_GARNER.md`](../../GPU/docs/algorithms/NTT_15SMOOTH_GARNER.md) · [`OUT_OF_CORE_TOOM.md`](../../GPU/docs/algorithms/OUT_OF_CORE_TOOM.md) · [`ooc-toom-pipeline.md`](../../GPU/docs/architecture/flows/ooc-toom-pipeline.md).

```mermaid
flowchart TB
    IN["fibtitan calc / list / campaign<br/>Orchestrateur Go 1.26.1 0-dep (DAG 11/13/4)"]
    PLAN["internal/sysinfo · PlanExecution<br/>SolveOptimalToomChain · Calibration B_leaf_GPU (D-02)"]
    IN --> PLAN

    R0["R0 : uint64-registers<br/>En processus Go<br/>&lt; 1 ms · 0 o disque"]
    R1["R1 : inproc-big-int<br/>Takahashi + Milestone DAG<br/>≤ 100 000 cibles · 0 subprocess"]
    IPC["Frontière TB-3 · IPC JSONL v4 (≤ 4 096 o/ligne)<br/>Lancement sans shell (SEC-EXEC-01)<br/>Protocole Commit-Then-Challenge"]

    PLAN -->|"N ≤ 93 fib / 92 lucas"| R0
    PLAN -->|"N ≤ 50M auto (sans override/resume) / inproc"| R1
    PLAN -->|"N &gt; 50M (worker natif)"| IPC

    R2["R2 : Feuille NTT 15-smooth<br/>fibtitan-cuda ou fibtitan-cpu<br/>RTX 5080 : ~F(37,1B) · 0 o disque"]
    R3R["R3 RAM : ooc-toom-ram<br/>Toom-Cook {6..2} ≤ RAM − 6 GiB<br/>F(100B) : 22,43–23,91 s · 0 o disque"]
    R3D["R3 NVMe : ooc-toom-incremental / sb2 / sb3<br/>SlabFile (io_uring → pread → fadvise)<br/>PUNCH_HOLE 4 MiB · D-08 (0 o rés.) · --resume"]

    IPC -->|"parentLimbs ≤ LeafLimbs"| R2
    IPC -->|"&gt; LeafLimbs · RAM"| R3R
    IPC -->|"&gt; LeafLimbs · NVMe"| R3D

    SEAL["Oracle Q128 / Binet 832 b / Pell + TitanCert v1/v1.1/v1.2<br/>Signature Ed25519 opt-in (v1.1/v1.2) · vérif. streaming .fibc/.lucc"]

    R0 --> SEAL
    R1 --> SEAL
    R2 --> SEAL
    R3R --> SEAL
    R3D --> SEAL

    classDef go fill:#f1f5f9,stroke:#334155,color:#0f172a,stroke-width:1.5px
    classDef fast fill:#d1fae5,stroke:#059669,color:#0f172a
    classDef ipc fill:#fef3c7,stroke:#d97706,color:#0f172a,stroke-width:1.5px
    classDef gpu fill:#ccfbf1,stroke:#0d9488,color:#0f172a
    classDef ooc fill:#fff7ed,stroke:#c2410c,color:#0f172a,stroke-width:1.5px
    classDef seal fill:#e0f2fe,stroke:#0284c7,color:#0f172a,stroke-width:1.5px
    class IN,PLAN go
    class R0,R1 fast
    class IPC ipc
    class R2 gpu
    class R3R,R3D ooc
    class SEAL seal
```

### 13.3.1. Les quatre régimes $\mathcal{R}_0$–$\mathcal{R}_3$ et le `Milestone DAG`

| Régime | Condition exacte (`[VÉRIFIÉ]`) | Exécution & mémoire | Plafond typique (RTX 5080 16 GiB [WDDM](annexes/A1-glossaire.md)) |
|---|---|---|---|
| **`R0`** (`uint64-registers`) | `N <= 93` (`R0MaxIndex`) pour `fib`, `N <= 92` (`r0LucasMaxIndex`) pour `lucas`/`pair` | En processus Go, 4 096 o RAM, 0 o disque, `< 1 ms` | $F(93) < 2^{64}$, $L(92) < 2^{64} < L(93)$ |
| **`R1`** (`inproc-big-int`) | `--engine inproc`, ou `--engine auto` avec `N <= 50_000_000` (`R1AutoMaxIndex`) sans `--leaf-limbs` ni `--resume` | Takahashi 2 carrés + `Milestone DAG` (`dag.BuildPlan`, `<= 100_000` cibles, opérateurs `SMALL`, `ADD_DELTA <= 64`, `TRIPLE`, `DOUBLE`, `DOUBLE_ADD1`, libération `FreeParents`) | `N <= 50M` (0 appel `nvidia-smi`, 0 sous-processus) |
| **`R2`** (`direct-15smooth`) | Worker natif, `parentLimbs <= LeafLimbs` (`parentLimbs = Limbs/2 + 2`) | Feuille NTT unique en VRAM (`4 × leafBytes` CUDA) ou RAM (`10 × leafBytes` CPU), **`+ plan.Limbs × 8 o` en mode `pair`** (`planR2Direct`, `plan.go:230-237`), 0 o disque | `B_leaf_GPU = 1,50 GiB` (`3 << 26` limbes), jusqu'à `~F(37,1B)` |
| **`R3`** (`ooc-toom-ram`, `ooc-toom-incremental`, `ooc-sb2-compact`, `ooc-sb3-compact`) | Worker natif, `parentLimbs > LeafLimbs` | `100%_RAM` sous `RAMAvail - 6 GiB`, sinon dalles `SlabFile` NVMe sous marge physique 35 GiB (mode `pair` `R3` / `RSK-PGM-11` : conserve la dalle Fibonacci `24 + 8L` o pendant la passe Lucas) | `~F(241B)` en RAM (50,98 GiB), jusqu'à $2{,}5 \times 10^{18}$ sur disque |

### 13.3.2. Les 12 kernels CUDA (0 débordement PTX `300/300`), triade `15-smooth` et staging PCIe

Contrairement à `CPU/` (`5-smooth`), `GPU/` exploite des longueurs de transformée **`15-smooth`** jusqu'à `MAX_15SMOOTH_NTT_LEN = 15 << 32 = 64_424_509_440` en utilisant la **même triade exacte de nombres premiers 64 bits** (`GPU/engines/common/primes_3p64.hpp`) : `P1 = 2^64 - 2^32 + 1` (`G1 = 7`), `P2 = 2^64 - 2^40 + 1` (`G2 = 19`) et `P3 = 2^64 - 241·2^32 + 1` (`G3 = 7`), offrant une marge dynamique vérifiée de **28,09 bits** au-dessus de `MAX_15SMOOTH_NTT_LEN · (2^64 - 1)^2`.

- **Les 12 kernels `__global__`** (`GPU/engines/cuda/src/cuda_leaf_15smooth.cu`, vérifiés `300/300` instanciations — `12 × 5` archs `sm_80, sm_86, sm_89, sm_90, sm_120` — à **0 cadre de pile** (*stack frame*) et **0 débordement de registres PTX** (*spill*) ; note : les 3 tests rapides de `make -C engines/cuda test-device` n'exécutent pas la feuille complète 1,50 GiB, activée explicitement via `--full-leaf` dans `test_cuda_leaf_device.cu:448`) :
  - Pré/post-traitement (2) : `k_reduce_pad_u64`, `k_reduce_from_tail`.
  - Têtes Winograd-3/5 `15-smooth` (2) : `k_dft_head_15smooth_fwd`, `k_dft_head_15smooth_inv`.
  - NTT [Bailey 4-step](annexes/A1-glossaire.md) (5) : `k_bailey_col_ntt_256`, `k_bailey_twiddle_transpose_32x33`, `k_bailey_row_ntt_256`, `k_bailey_row_sqr_roundtrip_256`, `k_pointwise_sqr_mul`.
  - **CRT `GPU-Garner` 192 bits** (3, **19,35 ms** `[MESURÉ]` sur feuille 1,50 GiB) : `k_gpu_garner_local`, `k_gpu_carry_scan_blocks`, `k_gpu_carry_propagate`.
- **Double staging PCIe 128 MiB & seuil d'amortissement** (`PINNED_STAGE_MAX_WORDS = 8 << 20`, soit `2 × 64 MiB` épinglés ; `min_gpu_conv_limbs = 65_536` dans `cuda_leaf_15smooth.cuh:65`, sous lequel le calcul bascule sur CPU pour éviter le coût du transfert PCIe) : *analogie des deux chariots en va-et-vient entre l'entrepôt (RAM) et l'atelier (GPU)* — pendant que le GPU calcule sur le premier tampon, le second transfère déjà la tranche suivante via DMA.
- **Plafond VRAM `<= 20 GiB` & calibration `B_leaf_GPU` (`D-02`)** : pour **tout GPU de VRAM totale `<= 20 GiB`** (y compris RTX 5080 sous Windows WDDM et Colab `T4 16 GiB`, `cuda_leaf_15smooth.cuh:499-500`), `fibtitan-cuda` plafonne son budget à **12,25 GiB** (12 544 MiB : 12,00 GiB de tampons + 256 MiB d'auxiliaires ; pic mesuré 12 295 MiB, `VmHWM = 6 406 MiB`). Les paliers de feuille calibrés vont de 1,50 GiB (16G / `T4`) à 2,50 GiB (`L4`), 4,00 GiB (`A100 40G`), 8,00 GiB (`A100/H100 80G`) et 10,00 GiB (`G4 96G`). Côté worker **`fibtitan-cpu`** (`GPU/engines/common/ntt_15smooth_3p64.hpp`), le calcul est tuilé en cache L1 (`L1_SUB_NTT_LEN = 4096`).

### 13.3.3. Vulgarisation Out-of-Core $\mathcal{R}_3$ : Toom-Cook sur disque, `SlabFile`, `PUNCH_HOLE` et `D-08`

Quand un calcul dépasse même la RAM totale de la machine (comme `F(500B)`, `F(1T)` ou les paliers `F(1,5T)..F(4,39T)`), `FibTitan` transforme le SSD NVMe en extension calculée de la mémoire grâce à quatre mécanismes :

1. **Toom-Cook sur disque (`{6, 5, 4, 3, 2}` et modes compacts `SB2x2`/`SB3x3`)** — *Analogie du puzzle sur petite table* : au lieu d'étaler toutes les pièces sur une table de cuisine de 12,25 GiB, on range les sous-blocs dans des tiroirs numérotés sur le NVMe, on ne monte sur la table qu'une feuille de 1,50 GiB à la fois, et on recolle les morceaux dans un accumulateur signé (`SignedSlab::assert_positive_or_zero`, 6 inverses impairs exacts mod $2^{64}$ : **`INV_MOD64_{3,5,15,45,1575,7875}`**, vérifiés par `static_assert` dans `toom_ooc.hpp:24-36`). Le solveur `SolveOptimalToomChain` (`GPU/internal/sysinfo/toom.go`) choisit la chaîne minimisant `T_GPU + T_NVMe` sous 6 GiB de réserve RAM OS.
2. **`SlabFile` Linux à 3 étages & `HugeU64Vec`** — La **sonde Go** (`GPU/internal/sysinfo/probe_io_linux.go:14`) appelle `syscall.RawSyscall(425, 0, 0, 0)` (sans `unsafe`) pour exposer `io_backend_mode`, tandis que le **worker C++** (`GPU/engines/common/slab_file.hpp:854-882`) tente directement `open(O_DIRECT)` puis `syscall(__NR_io_uring_setup, ...)` avant repli sur `EINVAL`/`EOPNOTSUPP` :
   - Étage 1 : **`io_uring_direct`** (`O_DIRECT`, `queue_depth = 16`, blocs 2 MiB, `0 liburing`).
   - Étage 2 : **`pread_pool_direct`** (`O_DIRECT`, pool 2..4 threads, défaut 2, `0 libaio`).
   - Étage 3 : **`buffered_fadvise`** (repli avec `POSIX_FADV_DONTNEED`).
   - Tampons mémoire alignés **`HugeU64Vec` 2 MiB THP** (`MADV_HUGEPAGE` dès `262_144` limbes) pour réduire les défauts TLB.
3. **Perforation [`FALLOC_FL_PUNCH_HOLE`](annexes/A1-glossaire.md)** — *Analogie du bloc-notes à anneaux* : dès qu'une dalle brouillon est consommée, `punch_consumed_prefix` signale au système de fichiers (`ext4` sur VHDX `SparseFile`) que ces blocs de **4 MiB** (`punch_granularity_bytes` borné `[4 KiB, 16 MiB]`, préallocation `prealloc_window_bytes` bornée `[4 MiB, 256 MiB]`, défaut 64 MiB `KEEP_SIZE`) peuvent être physiquement recyclés *en cours de calcul*.
4. **Règle `D-08`, checkpoints et profils A/B** : `purgeRunArtifacts` garantit **0 o résiduel** en sortie normale, erreur, timeout ou signal. En campagne longue, les checkpoints **`fibtitan-ckpt-v1`** (`--resume`, domaine `FIBTITAN-CKPT-V1`, `MaxCheckpointJSONBytes = 8192`, signature Ed25519 distincte `FIBTITAN-CKPT-SIG-V1`, verrou `flock`, `O_NOFOLLOW`, double état `state_a.fibc`/`state_b.fibc` exigeant la représentation `pair_F_Fp1` — `pair_F_Fm1`/`pair_F_L` rejetés au `--resume` selon `checkpoint.go:292`) permettent de reprendre après interruption. **Profil A** cible `C:` local (`~412 GiB` utiles, garde WSL2 physique `min(statfs(spillDir), statfs("/mnt/c")) - 35 GiB` dans `resolveWSL2DiskFree`, contrôle `MinReclaimRatio = 0,90` sur VHDX `SparseFile` après `F(1T)` via `scripts/campaign-win.ps1` — **validé à `100,19 %`**, `E-04` clos, rejet *fail-closed* de `FAT32`/`fuse.drivefs`/`G:`) ; **Profil B** cible un volume NVMe dédié (`>= 515 GiB` libres / `>= 1 To`). Les coupe-circuits globaux **`--max-tbw-gib 2500`** ([TBW](annexes/A1-glossaire.md)) et **`--min-nvme-gbs 3.0`** (déclenché si le jalon `F(500B)` figure dans la campagne) protègent **les deux profils A et B** (`GPU/internal/cli/campaign.go:24-29, 444-450`).

```mermaid
flowchart TB
    S1["1. Découpage Toom-Cook {6..2} / SB2x2·SB3x3<br/>SolveOptimalToomChain · dalles sur SlabFile NVMe<br/>io_uring_direct → pread_pool_direct → buffered_fadvise"]
    S2["2. Fenêtres RAM &amp; Double Staging PCIe<br/>Tampons HugeU64Vec 2 MiB THP (MADV_HUGEPAGE)<br/>DMA croisé 2 × 64 MiB épinglés (128 MiB)"]
    S3["3. Feuille GPU NTT 15-smooth (B_leaf_GPU = 1,50 GiB)<br/>12 kernels CUDA 0-spill (300/300) · VRAM ≤ 12,25 GiB<br/>Winograd-3/5 + Bailey 4-step + GPU-Garner (19,35 ms)"]
    S4["4. Interpolation exacte &amp; Perforation en vol<br/>SignedSlab + 6 inverses impairs mod 2^64 (INV_MOD64_*)<br/>FALLOC_FL_PUNCH_HOLE 4 MiB (ext4 VHDX SparseFile)"]
    S5{{"Bit final Takahashi atteint ?"}}
    S6["Checkpoint atomique opt-in<br/>fibtitan-ckpt-v1 (--resume)<br/>Ed25519 · flock · O_NOFOLLOW"]
    S7["5. Pas final + Commit-Then-Challenge + Purge D-08<br/>F(500B) 80,82 GiB · F(1T) 161,64 GiB [MESURÉ] → 0 o résiduel<br/>purgeRunArtifacts Go + VHDX 100,19 % (tout statut)"]

    S1 --> S2 --> S3 --> S4 --> S5
    S5 -->|"Non (prochain bit)"| S6
    S6 --> S1
    S5 -->|"Oui"| S7

    classDef slab fill:#f1f5f9,stroke:#334155,color:#0f172a
    classDef dma fill:#e0f2fe,stroke:#0284c7,color:#0f172a
    classDef cuda fill:#ccfbf1,stroke:#0d9488,color:#0f172a,stroke-width:1.5px
    classDef punch fill:#fff7ed,stroke:#c2410c,color:#0f172a,stroke-width:1.5px
    classDef dec fill:#fef3c7,stroke:#d97706,color:#0f172a,stroke-width:1.5px
    classDef ckpt fill:#ede9fe,stroke:#7c3aed,color:#0f172a
    classDef done fill:#d1fae5,stroke:#059669,color:#0f172a,stroke-width:1.5px
    class S1 slab
    class S2 dma
    class S3 cuda
    class S4 punch
    class S5 dec
    class S6 ckpt
    class S7 done
```

### 13.3.4. Chiffres `[MESURÉ]` et `[PROJETÉ]` (`GPU/docs/PERFORMANCE.md`)

Station de mesure `[MESURÉ]` : Intel Core Ultra 9 275HX (50,98 GiB WSL2), **RTX 5080 Laptop** (16 303 MiB, `sm_120`).

| Palier | Régime / Profil | Durée (moteur / mur) | RAM / VRAM | Disque pic / résiduel | Statut & `SHA-256[:12]` |
|---|---|---|---|---|---|
| **`F(10B)` `fib`** | `R2` RTX 5080 (0 CU) | **2,03 s** (2 032 ms moteur / 2 249 ms mur) | 1,87 GiB | 0 o / 0 o | `[MESURÉ]` · `725499faec5b` |
| **`F(10B)` `fib`** | `R2` Colab `T4` (0,04 CU) | **11,04 s** (11 037 ms) | 1,86 GiB | 0 o / 0 o | `[MESURÉ]` · `725499faec5b` |
| **`pair(10B)`** | `R2` RTX 5080 (`TitanCert v1.2`) | **2,72 s** (2 717 ms, `+34 %`) | 2,27 GiB | 0 o / 0 o | `[MESURÉ]` · `725499faec5b` / `2938c1eb7e42` |
| **`F(100B)` `fib`** | `R3` `ooc-toom-ram` (`Toom-3`) | **22,43–23,91 s** (24 214 ms mur sur `947df18`) | 21,80 GiB | 0 o / 0 o | `[MESURÉ]` · `a958718e6c54` |
| **`F(500B)` `fib`** | `R3` OOC NVMe (`Toom-[4,4]`) | **25 min 33,7 s** (1 533 720 ms mur) | 46,04 GiB (0 mémoire d'échange *swap*) | **80,82 GiB** / **0 o** | `[MESURÉ]` · `52c64c3a69be` |
| **`F(1T)` `fib`** | `R3` OOC NVMe (`Toom-[6,5]`, `io_uring_direct`) | **57 min 18,3 s** mur (3 438 289 ms ; `cert.elapsed_ms` 60 min 12,4 s WSL2) | 41,96 GiB (0 *swap*) | **161,64 GiB** / **0 o** (VHDX **100,19 %**) | `[MESURÉ]` · `a616fd17b779` |
| **`fibtitan verify`** | `TitanCert` (streaming `.fibc`/`.lucc` dispo.) | **8–10 ms** (`CERT_CONSISTENT_NOT_E2E_PROOF`) | $O(1)$ | 0 o | `[MESURÉ]` (`8 ms` sur `F(1T)`, `10 ms` sur `F(500B)`) |
| **`F(1,5T)`** | **Profil A** (`C:` `~412 GiB`, 0 CU) | 41–56 min (`1,5T..2T` @ 5 Go/s) | `<= 46 GiB` | 262,7 GiB | `[PROJETÉ]` (non exécuté) |
| **`F(2T)` `off` / `F(2,42T)` `sb2`** | **Profil A** (`C:` `~412 GiB`, 0 CU) | 41–56 min (`2T` @ 5 Go/s) / `> 60 min` (`2,42T`) | `<= 46 GiB` | 350,2 / 342,3 GiB (`<= 395` ckpt `⌊N/2⌋`) | `[PROJETÉ]` (non exécuté) |
| **`F(3,21T)` / `F(4T)` `sb2` / `F(4,39T)`** | **Profil B** (`>= 515 GiB` libres / NVMe `>= 1 To`) | ~2,3–5,5 h local / `<= 60 min` VM (NVMe `>= 5 Go/s`) | `<= 46 GiB` | 605,3 / 592,7–754,3 / 827,9 GiB | `[PROJETÉ]` (non exécuté) |

> **Détail vérifié `F(500B)` & `F(1T)`** (`GPU/docs/PERFORMANCE.md`) — **`F(500B)`** (`947df18`) : `bitlen = 347 120 956 815`, `5 423 764 951` limbes, trame logique `43 390 119 632` o (40,41 GiB), pic disque `86 780 239 224` o (80,82 GiB, **à 40 o près de `fibtitan plan`**), racine Merkle `015df424da8b...`, certificat de 2 058 o vérifié en 10 ms. **`F(1T)`** (`49ca254`, `1 000 000 000 000`, `0 CU`) : `bitlen = 694 241 913 630`, `10 847 529 901` limbes, trame logique `86 780 239 232` o (80,82 GiB), `sci = 4.258423e+208987640249` (`P=7`), `fibc_sha256 = a616fd17b779...`, `boundary_sha256 = 4dc69375f024...`, racine Merkle `e9411b25eae9...` (`16 MiB`), pic disque `173 560 478 520` o (**161,64 GiB, à `+56 o` de `fibtitan plan`**), `ram_peak = 41,96 GiB` (`0 o` *swap*), `16/16` premiers + Cassini + StepMod, certificat de **2 065 o** vérifié en **8 ms**, `0 o` résiduel (`D-08`) et restitution VHDX **`100,19 %`** (`28,96 → 273,31 → 28,50 GiB` à `t + 5 s`, **`E-04` clos**). *(Transparence : écart `+5,06 %` entre `cert.elapsed_ms = 3 612 394` WSL2 et `wall_ms = 3 438 289` hôte Windows ; `total_write_bytes` non relu suite à la purge `/tmp` à l'extinction automatique de la VM WSL2.)*

---

## 13.4. Preuve cryptographique, formats binaires et vérification croisée

**Synthèse architecturale.** Un calcul de 40 GiB sur un GPU ou un SSD comporte un risque non nul de corruption silencieuse (rayon cosmique, bogue pilote, inversion de bit — *bit-flip* — en mémoire). La plateforme `Fib` rend **toute erreur détectable en 8–10 ms** grâce à trois couches complémentaires : des trames binaires strictes, le protocole `Commit-Then-Challenge` (IPC JSONL v4, `MaxLineBytes = 4096`, `MaxStderrBytes = 64 KiB`) et un oracle mathématique identique dans `CPU/`, `GPU/` et le navigateur (`titancert-wasm`). **DCD détaillés** : [`TITANCERT_ORACLE.md`](../../GPU/docs/algorithms/TITANCERT_ORACLE.md) · [`ipc-commit-challenge.md`](../../GPU/docs/architecture/flows/ipc-commit-challenge.md) · [`wasm-verifier-flow.md`](../../GPU/docs/architecture/flows/wasm-verifier-flow.md) · [`GPU/ADR-0002`](../../GPU/docs/adr/0002-lucas-lucc-titancert-v12.md).

### 13.4.1. Vulgarisation `Commit-Then-Challenge` : l'enveloppe scellée

*Analogie* : imaginez un élève (le worker natif C++/CUDA) qui rend un examen de plusieurs milliards de chiffres. Pour éviter qu'il ne « devine » ou n'adapte sa réponse au correcteur, il doit **d'abord glisser son résultat et ses empreintes dans une enveloppe scellée** (`COMMIT_ITEM`). Seulement **après** réception du scellé, le professeur (l'orchestrateur Go) lance des dés cryptographiques pour tirer 16 à 32 nombres premiers aléatoires de 63 bits (`CHALLENGE_ITEM`) et exige le reste de la division du nombre géant par chacun d'eux (`PROOF_ITEM`). Comme la probabilité qu'un résultat corrompu passe tous les tests modulaires est inférieure à $2^{-992}$ (`k = 16`, `16 × 62` bits) voire $2^{-1984}$ (`k = 32`, `-challenge-primes 32`), toute corruption accidentelle est démasquée instantanément. *(Limite honnête documentée dans `GPU/internal/protocol/protocol.go` : face à un prouveur malveillant byzantin, seul le contrôle binaire intégral `--format bin` donnant `VERIFIED_END_TO_END` ou la comparaison croisée `CompareCerts` fait foi.)*

```mermaid
sequenceDiagram
    autonumber
    participant GO as Orchestrateur Go<br/>(fibtitan)
    participant WK as Worker natif<br/>(CPU / CUDA)
    participant WASM as Vérificateur<br/>titancert-wasm

    GO->>WK: Lancement sans shell (SEC-EXEC-01) + INIT (JSONL v4)
    WK-->>GO: PROGRESS* (télémétrie ≤ 4 096 o / ligne)
    Note over WK: Fin du calcul<br/>(ex. F(500B) = 40,41 GiB · F(1T) = 80,82 GiB)
    WK->>GO: COMMIT_ITEM (SHA-256, bornes, sci61,<br/>Cassini, step_mod_ok, lucas_identity_ok?, Merkle)
    Note over GO: 1. Valide l'engagement :<br/>Q128, Binet 832 b, M1/M2, sci61<br/>2. Tire 16..32 premiers 63 b CSPRNG<br/>(hors 42 ForbiddenPrimes · Sinclair-7)
    GO->>WK: CHALLENGE_ITEM (liste p_1 .. p_k)
    WK->>GO: PROOF_ITEM (résidus mod p_i + lucas_residues?)
    Note over GO: Vérifie résidus mod p_i + Pell<br/>(recalcul Merkle/flux si --format bin)
    WK-->>GO: DONE (télémétrie I/O · purge D-08 worker + Go)
    Note over GO: Scelle TitanCert v1 / v1.1 / v1.2<br/>Ed25519 opt-in v1.1/v1.2 (run.go)
    GO-->>WASM: TitanCert v1/v1.1/v1.2 (≤ 4 096 o / 6 144 o pair · hors-ligne)
    Note over WASM: VerifyCertJSON / CompareCerts<br/>ou File.slice() 16 MiB (RAM O(1))
```

### 13.4.2. Contrats binaires, oracles mathématiques et vérificateur `titancert-wasm`

| Artefact / Oracle | Paramètres exacts (`[VÉRIFIÉ]`) | Rôle et propriété de sécurité |
|---|---|---|
| **Trames [`"FIBC"` v1 & `"LUCC"` v1](annexes/A1-glossaire.md)** | En-tête fixe 24 o LE (`magic[4]`, `version = 1`, `n u64`, `bitlen u64 <= 2^61`) + `L = ⌈bitlen/64⌉` limbes (`8L` o) | `FIBC` : `bitlen == 0 ⇔ n == 0` ; `LUCC` : `bitlen >= 1`. Tampon streaming **256 KiB** (`CPU/`) et **128 KiB** (`StreamChunkLimbs = 16384`, `GPU/internal/fibc/fibc.go:25`). Frontières `BoundaryLimbWindow = 8` (`FIBTITAN-BOUNDARY-V1` / `FIBTITAN-LUCAS-BOUNDARY-V1`). |
| **`ForbiddenPrimes` (42) & Sinclair-7** | Exclut `P1`, `P2`, `P3`, `M1`, `M2`, `1000000007`, etc. ; `sinclair7Bases = {2, 325, 9375, 28178, 450775, 9780504, 1795265022}` | Empêche que les défis aléatoires ne coïncident avec les modules de calcul internes (angle mort CRT). |
| **Témoins fixes `M1`, `M2`** | `M1 = 2^63 - 25` (`0x7fffffffffffffe7`), `M2 = 2^62 - 57` (`0x3fffffffffffffc7`) | Vérifications rapides d'étape (Cassini mod `M1`, `step_mod_ok`, reprise checkpoint `fibtitan-ckpt-v1`). |
| **`ExactBitlen` / `ExactBitlenLucas` Q128** | Virgule fixe 128 bits (`log2PhiHi = 0xb1b9d68a8e53425d`, `fracHalfLog2FiveHi = 0x2934f0979a3715fc` pour `ExactBitlen` seul) ; `ExactBitlenLucas(0) = 2`, `(n >= 1) = floor(n·log2(φ)) + 1` | Prouve la longueur binaire exacte jusqu'à $N = 2{,}5 \times 10^{18}$ sans `float64`. |
| **Binet 832 bits & identité de Pell** | `binetPrec = 832` bits (`VerifyTopLimbsBinet`) ; `CheckPellIdentityMod` : $L(N)^2 - 5F(N)^2 \equiv 4(-1)^N \pmod{p_i}$ | Verrouille les limbes de tête sans recalcul et lie cryptographiquement $L(N)$ à $F(N)$. |
| **Merkle RFC 6962 (16 MiB)** | Blocs puissance de 2 dans `[1 MiB, 64 MiB]`, défaut 16 MiB, domaines `FIBTITAN-MERKLE-{LEAF,NODE}-V1`, promotion droite | Résistant à CVE-2012-2459 ; calcul en streaming $O(1)$ RAM (`[64][32]byte`). |
| **`TitanCert v1 / v1.1 / v1.2` + Ed25519** | 37 champs dans la struct Go `TitanCertificate` (`omitempty` selon version ; 28 champs émis en `v1.2 lucas` via `lucasWire` dans `CPU/internal/cert/schema.go:102` et `lucasOnlyCertWire` dans `GPU/internal/oracle/lucas.go:46`) ; plafonds `<= 4 096 o` (`<= 6 144 o` en `v1.2 pair`, lecture max 64 KiB) ; `FIBTITAN-SIG-V1 \|\| pubkey(32 o) \|\| cert_sha256(32 o)` | Ed25519, Merkle et télémétrie réservés à **`v1.1` et `v1.2`** (refusés sur `v1`). Séparation stricte : `v1.2 lucas` interdit les 9 clés Fibonacci ; `v1`/`v1.1` interdisent les 11 clés `v1.2` (`DisallowUnknownFields`). Clé privée POSIX `0600`. |
| **`titancert-wasm` (`GPU/web/verifier/`)** | `GOOS=js GOARCH=wasm`, 0 CDN, `0 package.json`, `STREAM_CHUNK_BYTES = 16 MiB` (`File.slice()`), `VerifyCertJSON`, `CompareCertsJSON`, `VerifyMerkleInclusionJSON`, `maxTrackedMerkleLeaves = 4096` | *Analogie du train de 40 GiB inspecté wagon par wagon* : vérifie en navigateur hors-ligne en RAM $O(1)$ (16 MiB + table de suivi négligeable `4096 × 32 o = 128 KiB` pour les preuves d'inclusion) ; `maxTrackedMerkleLeaves = 4096` borne uniquement ces preuves partielles (64 GiB max à 16 MiB/bloc), la racine Merkle streaming continuant en $O(1)$ au-delà. |

### 13.4.3. Portée exacte des preuves formelles (`formal/`)

Pour conserver une honnêteté épistémique complète, il faut distinguer **ce qui est prouvé formellement par AST** de ce qui est vérifié par tests et contrats croisés :

- **Z3 SMT `QF_BV` (55 obligations `(check-sat)` / `(check-sat-using qfbv)` dans 4 fichiers `.smt2`)** : `ntt_arith.smt2` (23), `garner_192.smt2` (18), `memory_sat.smt2` (10), `oracle_bitlen.smt2` (4). Le verrou `formal/smt/ast_lock.json` (`gen_smt.go`) lie exclusivement **8 fichiers Go de `CPU/internal/`** (`ntt_primes.go`, `ntt_ref.go`, `ntt_3p64.go`, `budget.go`, `gc_control.go`, `types.go`, `oracle.go`, `format.go`). Aucun fichier source de `GPU/` n'est directement verrouillé par `ast_lock.json` ; la cohérence des constantes partagées (`P1..P3`, Garner 192b, Q128, `MaxBitlen`) est garantie par la Règle 7 de `scripts/verify_docs.go` et `GoldenVectorsAligned`.
- **TLA+ / TLC** : [`GCController.tla`](../../formal/tla/GCController.tla) couvre `CPU/internal/fib/gc_control.go` (44 199 états + témoin négatif `SharedBug`) ; [`CockpitScheduler.tla`](../../formal/tla/CockpitScheduler.tla) modélise l'exclusion mutuelle du sémaphore `gpuLocalSem` (35 364 états, `<= 1` job GPU local concurrent) ; [`ProcessSupervision.tla`](../../formal/tla/ProcessSupervision.tla) couvre la supervision `Cockpit/`/WSL (136 états incluant `fallback_stop`).
- **Tests property-based & fuzzing** : `rapid` (`CPU/internal/fib/property_test.go`, `merkle_rapid_test.go`) et fuzzing natif Go (`CPU/` 10 cibles, `GPU/` 3 cibles).

> **Traçabilité DAS** ([`11-adr-compromis.md`](11-adr-compromis.md) · [`annexes/A2-tracabilite.md`](annexes/A2-tracabilite.md)) — Ce chapitre éclaire directement les décisions **`ADR-001`..`ADR-006`** et **`ADR-010`**, ainsi que `CPU/ADR-0017..0019`, `GPU/ADR-0001` et [`GPU/ADR-0002`](../../GPU/docs/adr/0002-lucas-lucc-titancert-v12.md) (Lucas/`LUCC`/`TitanCert v1.2`). Il répond aux invariants **`INV-01`..`INV-06`**, **`INV-08`** et **`INV-10`**, et aux scénarios de qualité **`QAS-01`..`QAS-04`**.

---

## 13.5. Comparaison synthétique `CPU/` vs `GPU/`, guide de choix et FAQ

**Synthèse opérationnelle.** `CPU/` et `GPU/` ne sont pas redondants : ils forment une paire **complémentaire de vérification croisée** où deux piles technologiques indépendantes (Go + Plan 9 ASM `5-smooth` contre C++20/CUDA `15-smooth` + Toom-Cook NVMe) doivent converger sur exactement le même `SHA-256`.

| Dimension | `CPU/` — *FibCalc* `v6.0.0` | `GPU/` — *FibTitan* |
|---|---|---|
| **Langages & dépendances** | Go `1.26.1` + 61 noyaux Plan 9 ASM (`0 zmm`), 3 deps Go directes (`x/sync`, `x/sys`, `rapid` test), `0 unsafe` | Go `1.26.1` `0-dep` + workers C++20 / CUDA C++20 (`0` lib externe, `--cudart static`, `0 zmm` : `-mno-avx512f` CUDA + garde `objdump -d` CPU), `unsafe` confiné à `probe_windows.go` (3 appels Win32) |
| **DAG bijectif (`arch_test.go`)** | **`9/7`** (2 feuilles pures) | **`11/13/4`** (4 feuilles pures) |
| **Algorithmes majeurs** | `fast` (Takahashi), `matrix` (`FibSym` + Strassen-Winograd), `all` (croisé) ; Karatsuba → Fermat `704` → NTT `5-smooth` (Direct/Compact) | `R0` `uint64`, `R1` `inproc` + `Milestone DAG`, `R2` NTT `15-smooth` (12 kernels CUDA 0 débordement PTX `300/300` / CPU), `R3` (`ooc-toom-ram`, `ooc-toom-incremental`, `ooc-sb2-compact`, `ooc-sb3-compact`) |
| **Modes mémoire & disque** | 100 % RAM (`Arena ~2,66×`, `Bump`, `LRU 64 MiB`, `GCController`), Compact dès `-memory-limit < 48 GiB` | RAM (`ooc-toom-ram` sous `RAM - 6 GiB`) + **Out-of-Core NVMe** (`SlabFile` 3 étages, `THP 2 MiB`, `PUNCH_HOLE 4 MiB`, `D-08` 0 o, `--resume`) |
| **Chiffres `[MESURÉ]` clés** | `F(10B)` **7,374 s** (9,98 GiB) · `F(100B)` Direct **104,375 s** (40,51 GiB) / Compact **130,519 s** (28,34 GiB) | `F(10B)` **2,03 s** moteur / 2,25 s mur (1,87 GiB) · `pair(10B)` **2,72 s** · `F(100B)` **22,43–23,91 s** (21,80 GiB) · `F(500B)` **25 min 33,7 s** (80,82 GiB pic) · **`F(1T)`** **57 min 18,3 s** mur (161,64 GiB pic, **0 o** résiduel, VHDX **100,19 %**) |
| **Portée des preuves formelles** | Directe : 8 fichiers verrouillés dans `ast_lock.json` (55 obligations Z3 `QF_BV`) + `GCController.tla` | Indirecte (constantes alignées par `verify_docs.go` Règle 7 & `GoldenVectorsAligned`) + `gpuLocalSem` dans `CockpitScheduler.tla` |
| **Meilleur usage recommandé** | Audits indépendants Go pur/ASM, machines sans GPU NVIDIA, démonstration formelle directe, `F(100B)` sous 32 GiB RAM (Compact) | Vitesse maximale `>= 10B`, `pair` natif `v1.2`, campagnes OOC `>= 250B` (`F(500B)` & `F(1T)` `[MESURÉ]`, reliquat Profil A `1,5T..2,42T` / B `[PROJETÉ]`), vérification client `titancert-wasm` |

```mermaid
flowchart TD
    Q1{{"N ≤ 50M (R1AutoMaxIndex)<br/>ou liste ≤ 100 000 cibles ?"}}
    Q1 -->|"Oui"| A1["fibtitan R0 (&lt; 1 ms) / R1 (inproc)<br/>ou fibcalc -algo all (audit croisé fast ‖ matrix)"]
    Q1 -->|"Non (&gt; 50M)"| Q2{{"GPU NVIDIA sm_80..120<br/>disponible ?"}}

    Q2 -->|"Non (CPU seul)"| Q3{{"RAM disponible &lt; 48 GiB<br/>(ex. 32 GiB pour F(100B)) ?"}}
    Q3 -->|"Oui"| A2["fibcalc -memory-limit &lt; 48G<br/>Compact : 28,34 GiB · 130,5 s (bench 44G)<br/>ou fibtitan --engine cpu (OOC NVMe)"]
    Q3 -->|"Non (≥ 48 GiB)"| A3["fibcalc Direct (-pgo=auto)<br/>F(100B) : 40,51 GiB · 104,4 s<br/>Audit croisé : -algo all (fast ‖ matrix)"]

    Q2 -->|"Oui (CUDA)"| Q4{{"Tient dans RAM − 6 GiB ?<br/>(ex. ≤ ~241B sur 50,98 GiB)"}}
    Q4 -->|"Oui"| A4["fibtitan --engine cuda<br/>R2 (≤ 37B) ou R3 ooc-toom-ram<br/>F(100B) : 22,43–23,91 s · 0 o disque"]
    Q4 -->|"Non (&gt; RAM − 6 GiB)"| A5["fibtitan OOC NVMe (--resume)<br/>F(500B) 25m 33,7s · F(1T) 57m 18,3s [MESURÉ] · 0 o<br/>Profil A (1,5T..2,42T) / B (≤ 4,39T) [PROJETÉ]"]

    classDef dec fill:#fef3c7,stroke:#d97706,color:#0f172a,stroke-width:1.5px
    classDef fast fill:#d1fae5,stroke:#059669,color:#0f172a
    classDef cpu fill:#e0f2fe,stroke:#0284c7,color:#0f172a
    classDef gpu fill:#ccfbf1,stroke:#0d9488,color:#0f172a
    classDef ooc fill:#fff7ed,stroke:#c2410c,color:#0f172a,stroke-width:1.5px
    class Q1,Q2,Q3,Q4 dec
    class A1 fast
    class A2,A3 cpu
    class A4 gpu
    class A5 ooc
```

### Foire aux questions (FAQ)

- **Pourquoi ne pas utiliser `libgmp` ou `math/big` ?** `libgmp` introduit une dépendance CGo/dynamique tierce (contraire à `ADR-002`, fragile sur WSL2/Colab/SSH) et empêche l'optimisation fine NTT `3×64` + contrôle `Arena`/`D-08`. `math/big` n'a ni Fermat FFT ni NTT ni Out-of-Core NVMe : il est banni des paquets chauds de `CPU/` (utilisé seulement hors chemin chaud dans `internal/fibc/sci_fallback.go:4`, `internal/cert/binet.go:7` et `cmd/generate-golden/main.go:12`), tandis que dans `GPU/` il sert en `R1` et dans `internal/oracle/{oracle,lucas}.go` pour les bornes `big.Float` Binet 832 bits.
- **Pourquoi `CPU/` met-il 104 s et `GPU/` 23 s pour `F(100B)` ?** À `100B`, `GPU/` exécute un calcul `R3` **100 % en RAM** (`ooc-toom-ram`, `Toom-3`, 21,80 GiB) — le débordement OOC NVMe ne démarre qu'au-delà de `~F(241B)` sur 50,98 GiB WSL2. La bande passante GDDR7 de la RTX 5080 et les 12 kernels CUDA `15-smooth` avec `GPU-Garner` (19,35 ms/feuille) accélèrent massivement les feuilles face à la DDR5 CPU.
- **Un fichier `.cert.json` seul protège-t-il contre un tricheur ?** Non : il protège contre la corruption accidentelle (SDC, inversion de bit, bogue) avec une probabilité d'erreur $< 2^{-992}$ (`k = 16`) à $< 2^{-1984}$ (`k = 32`). Face à un prouveur malveillant, seul le contrôle intégral `--format bin` (`VERIFIED_END_TO_END`) ou la comparaison croisée de deux moteurs indépendants (`CompareCerts`) fait foi.
- **Pourquoi le disque retombe-t-il à 0 o après `F(500B)` (pic de 80,82 GiB) et `F(1T)` (pic de 161,64 GiB) ?** La perforation `FALLOC_FL_PUNCH_HOLE` (blocs de 4 MiB) recycle les dalles consommées *en vol*, puis la règle `D-08` (`purgeRunArtifacts` côté Go et nettoyage worker) supprime systématiquement tout fichier temporaire à la sortie — succès, erreur, timeout ou signal (restitution VHDX mesurée à **100,19 %** à `t + 5 s` après `F(1T)`, `E-04` clos).

> **Encadré d'honnêteté épistémique — Nuances et écarts mineurs relevés entre docs historiques et code (`[VÉRIFIÉ]`)** :
> 1. **Corps historiques `CPU/ADR-0017` et `ADR-0018`** : certains passages historiques citent 868 MiB, `23/48` DAG ou 9 noyaux `arith` ; le code `v6.0.0` réel fait foi (1 536 MiB, DAG `9/7`, 11 noyaux `arith_amd64.s` / 10 `arith_arm64.s` = **61** total, `EngineConfig.ForcePureGo`, et **68,92 GiB** exacts à `200B` contre 68,91 arrondi dans l'addendum).
> 2. **`EstimateMemory(100B)` (37,51 GiB) < pic Direct mesuré (40,511 GiB)** : comportement intentionnel (`ADR-0017` D4) pour permettre à `-memory-limit < 48 GiB` de déclencher le mode Compact (28,335 GiB).
> 3. **Version Go de mesure vs directive `go.mod`** : les `go.mod` ciblent `go 1.26.1` ; les mesures de référence de `PERFORMANCE.md` ont été exécutées sur la chaîne d'outils (*toolchain*) de la station `go 1.27.5`.
> 4. **Commentaire `GPU-Garner` et plafonds VRAM** : un commentaire dans `cuda_leaf_15smooth.cuh:66` évoque `~26 ms`, alors que la mesure réelle est **19,35 ms** `[MESURÉ]` ; le budget CUDA plafonne à 12,25 GiB (12 544 MiB) pour tout GPU `<= 20 GiB`, le test matériel vérifie `<= 12,5 GiB`, et la mesure réelle atteint 12 295 MiB.
> 5. **Calibration `CalibrateGPULeafLimbs` Go vs CUDA (`< 14 GiB` VRAM)** : `GPU/internal/sysinfo/plan.go` démarre au palier `<= 20 GiB → 1,50 GiB`, tandis que `cuda_leaf_15smooth.cuh` prévoit aussi 0,25 GiB (`< 8 GiB`) et 0,75 GiB (`8–13 GiB`) avec des seuils IEC abaissés ; sur un GPU de moins de 14 GiB, l'estimation Go sur-évalue donc la feuille par rapport au worker CUDA.
> 6. **Drapeau `-mno-avx512f`** : explicite dans `GPU/engines/cuda/Makefile`, absent de `GPU/engines/cpu/Makefile` (qui demeure garanti `0 zmm` par le contrôle post-compilation `objdump -d`).

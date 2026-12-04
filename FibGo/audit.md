# PRD & Audit de Performance — Optimisation du moteur de calcul FibCalc (`FibGo`)

**Version** : 1.0 · **Date** : 2026-12-04  
**Statut** : Product Requirement Definition (PRD) issu d'un audit approfondi en lecture et profilage  
**Périmètre audité** : [`FibGo/`](file:///home/antigravity/agbruneau/Fibonacci/FibGo) (module `github.com/agbruneau/FibGo`, révision `42fbb06`, 22 paquets Go dont 19 sous `internal/` et 2 sous `cmd/`, **17 221 lignes** de production hors tests, **30 214 lignes** de tests)  
**Environnement de mesure empirique** :
- *Mesures en direct (audit 2026-12-04)* : Linux (`linux/amd64`), Go `1.26.1`, Intel Xeon @ 2,30 GHz (2 vCPU, AVX2 / BMI1 / BMI2 / FMA, L3 45 Mio), 7,8 Gio RAM, `libgmp-dev` `2:6.3.0+dfsg-2ubuntu6.1`.
- *Artefacts de référence multi-cœurs du dépôt croisés* : [`cmd/fibcalc/default.pgo`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/cmd/fibcalc/default.pgo) (448,43 s d'échantillons CPU du 2026-07-07), [`docs/audits/bench-baseline.txt`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/docs/audits/bench-baseline.txt) (linux/amd64, 24 threads), [`docs/audits/bench-scale-2026-09.txt`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/docs/audits/bench-scale-2026-09.txt) (Windows 11, Intel Core Ultra 9 275HX, 24 threads, Go 1.27.0), [`docs/audits/mem-baseline-2026-09.txt`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/docs/audits/mem-baseline-2026-09.txt), [`docs/audits/bench-gmp-2026-09.txt`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/docs/audits/bench-gmp-2026-09.txt) et [`docs/CALIBRATION.md`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/docs/CALIBRATION.md).

**Synthèse exécutive** : Le socle `FibGo` est fonctionnellement sain (tests unitaires, gardes d'architecture et contrat d'erreurs conformes), mais notre audit de profondeur met en évidence **14 anomalies de performance prouvées (`ANOM-01` à `ANOM-14`)** qui dégradent sévèrement la latence, la consommation mémoire et la prévisibilité sous charge :
1. Un conflit critique entre `PreWarmPools`, `GOMEMLIMIT` et `runtime.ReadMemStats` dans [`GCController`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/fibonacci/memory/gc_control.go#L59-L170) déclenche **29 à 209 cycles GC d'urgence** en plein calcul concurrent (`--algo all`), ajoutant jusqu'à +50 % de latence sur `MatrixExp` (`ANOM-01`).
2. [`EstimateBumpCapacity`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/bigfft/bump.go#L209-L244) sous-estime d'un facteur $> 2$ la capacité requise par `fftmulTo` et diverge sur le plafond `k=15` vs `k=16` (`ANOM-02`), provoquant `8,71 Mio` de replis sur le tas à `MatrixExp/10M`.
3. [`prepareStateForN`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/fibonacci/fastdoubling.go#L325-L359) laisse 50 % de la `CalculationArena` inutilisés tout en sous-dimensionnant chaque slot de 182 mots à $F(10^7)$, forçant [`(*Poly).IntTo`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/bigfft/fft_poly.go#L109-L138) à réallouer sur le tas (`6,18 Mio`) à la dernière étape (`ANOM-03`).
4. Une fermeture `body` dans [`executeReconstruction`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/bigfft/fft_recursion.go#L246-L258) s'échappe sur le tas à chaque appel récursif, générant **91,5 % à 98,6 % du nombre total d'objets alloués** (`ANOM-04`).
5. Le mode CLI `-d` (sans `-c`) paie une conversion décimale complète (~**1,56 s** à $N = 10^7$, multipliant le temps réel par **10,1×**), doublée en cas d'export `-o` (~**20 s** de conversion séquentielle à $N = 10^8$) (`ANOM-06`).

Ce document spécifie **12 exigences produit d'optimisation (`REQ-PERF-01` à `REQ-PERF-12`)**, priorisées de `P0` à `P3`, accompagnées de leurs modèles mathématiques, critères d'acceptation mesurables et jalons de livraison respectant les ADR du projet.

---

## 1. Vision Produit, Périmètre et Objectifs de Performance

### 1.1 Énoncé du problème

Neuf campagnes d'audit antérieures (mai à novembre 2026) ont doté `FibGo` d'une architecture modulaire stricte ([`internal/arch_test.go`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/arch_test.go)), d'une gestion d'erreurs robuste ([`ADR-0002`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/docs/adr/0002-recover-strategy.md)), d'une couverture de tests supérieure à 94 % et d'une instrumentation fiable. Toutefois, ces optimisations historiques (arène $\times 10$, `BumpAllocator`, pré-chauffage des pools, `GCController`, cache LRU de transformées, heuristiques matérielles, PGO) ont été empilées par strates sans ré-audit holistique de leurs interactions à l'exécution.

Il en résulte trois classes de déperditions majeures :
- **Friction mémoire & GC** : des mécanismes conçus pour éliminer les allocations et le GC provoquent paradoxalement des rafales de cycles GC STW, des fuites de fermetures sur le tas et des allocations hors arène à l'itération la plus coûteuse.
- **Surcoût arithmétique et algorithmique** : la boucle de doublement exécute 3 multiplications jusqu'au dernier bit inclus (gaspillant jusqu'à deux tiers du travail final), les décalages de Fermat et divisions par $2^k$ font deux passes et des copies évitables, et la FFT s'arrête à un seul niveau de décomposition.
- **Surcoût d'interface et de calibration** : la conversion décimale de `math/big` domine le temps total CLI dès qu'une métrique ou une écriture fichier est demandée, tandis que les heuristiques sans profil choisissent des seuils mesurés comme contre-productifs.

### 1.2 Objectifs quantifiés (OKRs / SLOs)

| ID | Dimension | État actuel mesuré | Cible PRD | Métrique / Protocole de vérification |
|---|---|---|---|---|
| **O1** | **Temps de calcul pur (`Calculate`)** | `FastDoubling`: `123,0 ms` (2 vCPU) / `32,3 ms` (24 threads) à $10^7$; `MatrixExp`: `291,3 ms` (2 vCPU) à $10^7$ | **$-25\,\%$ à $-45\,\%$** sur `FastDoubling` et `FFTBased` ($N \in [10^6, 10^8]$) ; **$-35\,\%$ à $-60\,\%$** sur `MatrixExp` ($N \ge 10^7$) | `benchstat` A/B entrelacé (protocole ABBA, `-count=10`) sur `BenchmarkFibonacci/(FastDoubling\|MatrixExp\|FFTBased)` |
| **O2** | **Frugalité mémoire & Stabilité GC** | **29 à 209 cycles GC** sous `--algo all -gc-control auto` ; **~13 484 allocs/op** sur `FastDoubling/10M` ; repli tas `8,71 Mio` sur `BumpAllocator` | **0 cycle GC** en région gardée (`auto`) ; **$< 250$ allocs/op** sur `FastDoubling/10M` ($> -98\,\%$) ; **0 octet** de débordement tas dans `BumpAllocator.Alloc` et `(*Poly).IntTo` | `-log-level debug` (`gc_cycles=0`), `go test -benchmem`, profils `pprof -sample_index=alloc_objects` / `alloc_space` |
| **O3** | **Réactivité CLI & Rendu décimal** | `fibcalc -n 10000000 -algo fast -d` (sans `-c`) : `1,733 s` (`-d -o` : `2,995 s`) ; `-n 100000000 -q` : `22,1 s` | `-d` sans `-c` : **$< 0,18\text{ s}$** ($\approx \times 10$) ; `-d -o` : **$-40\,\%$ à $-50\,\%$** ; rendu complet (`-c`/`-v`/`-q`/`-o`) **$\times 3$ à $\times 6$** plus rapide | Chronométrage mural CLI binaire PGO sur $N = 10^7$ et $N = 10^8$ |
| **O4** | **Passage à l'échelle asymptotique** | Plafond $\Theta(n^{\log_2 3})$ dès $N > 9{,}06 \cdot 10^8$ ($k = 16$ saturé, résidus Karatsuba linéaires) | **$O(n \log n \log \log n)$** effectif grâce à la récursion FFT dans `fermat.Mul` / `fermat.Sqr` | Mesure `BenchmarkFibonacci` / `bigfft` au-delà de $10^7$ mots par résidu |
| **O5** | **Non-régression & Qualité** | Gate `check.sh` vert, couverture `94,3 %`, 47 arêtes dans `arch_test.go` | **0 régression $> 5\,\%$** sur aucun palier `100K`–`100M` ; `scripts/check.sh`, `GOARCH=386`, `-tags purego` et `-tags gmp` verts à 100 % | `bash scripts/check.sh`, CI cross-build, `benchstat` contre baseline |

### 1.3 Périmètre du PRD

- **Dans le périmètre (*In-Scope*)** :
  - Moteur arithmétique FFT : [`internal/bigfft/`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/bigfft) (`fft.go`, `fft_core.go`, `fft_poly.go`, `fft_recursion.go`, `fermat.go`, `arith_decl.go`, `arith_purego.go`, `bump.go`, `pool.go`, `pool_warming.go`, `memory_est.go`, `fft_cache.go`).
  - Moteurs Fibonacci et mémoire : [`internal/fibonacci/`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/fibonacci) (boucles de doublement, stratégies, matrice/Strassen, arène, budget mémoire, contrôle GC, `modular.go`, `calculator_gmp.go`, `fibmath/`).
  - Couches pilotage, configuration, présentation et métriques : [`internal/config/`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/config), [`internal/calibration/`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/calibration), [`internal/cli/`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/cli), [`internal/app/`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/app), [`internal/metrics/`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/metrics), [`internal/tui/`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/tui), [`cmd/fibcalc/default.pgo`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/cmd/fibcalc/default.pgo).
- **Hors périmètre (*Out-of-Scope*)** :
  - Ajout de nouvelles bibliothèques C/C++ tierces (contrainte ADR-010 dans `ARCH.md` / [`GMP.md`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/docs/algorithms/GMP.md#L167-L173) : seuls `math/big` et `libgmp` sous `-tags gmp` sont admis).
  - Modification des codes de sortie POSIX contractuels ([`internal/apperrors/errors.go`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/apperrors/errors.go)) ou des règles d'architecture ([`internal/arch_test.go`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/arch_test.go)).
  - Réintroduction d'un gestionnaire de seuils dynamiques par itération (supprimé par [`ADR-0013 D1`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/docs/adr/0013-evaluation-2026-09-decisions.md#L28)).

---

## 2. Diagnostic Empirique & Cartographie des Goulots d'Étranglement

### 2.1 Anatomie CPU du chemin chaud (`cmd/fibcalc/default.pgo`)

L'inspection du profil PGO archivé (`go tool pprof -top cmd/fibcalc/default.pgo`, 448,43 s d'échantillons CPU cumulés sur 136,72 s d'exécution multi-cœurs des trois benchmarks `FastDoubling`, `MatrixExp`, `FFTBased`) révèle la répartition exacte du temps processeur :

| Fonction / Symbole | Temps `flat` | `% flat` | Temps `cum` | `% cum` | Interprétation |
|---|---|---|---|---|---|
| `math/big.addMulVVWW` | `209,77 s` | **46,78 %** | `209,77 s` | **46,78 %** | Noyau assembleur de multiplication/accumulation (`math/big` & Karatsuba) |
| `math/big.subVV` | `43,65 s` | **9,73 %** | `43,65 s` | **9,73 %** | Soustraction vectorielle (Karatsuba + papillons FFT) |
| `math/big.addVV` | `43,16 s` | **9,62 %** | `43,16 s` | **9,62 %** | Addition vectorielle (Karatsuba + papillons FFT + recombinaison) |
| `math/big.lshVU` | `26,97 s` | **6,01 %** | `26,97 s` | **6,01 %** | Décalage bit-à-bit dans `fermat.Shift` et `basicSqr` |
| `runtime.memclrNoHeapPointers` | `11,86 s` | **2,64 %** | `11,86 s` | **2,64 %** | Mise à zéro de tampons (`acquire*`, `Alloc`, `basicMul`/`basicSqr`) |
| `math/big.basicMul` | `11,38 s` | **2,54 %** | `160,02 s` | **35,68 %** | Base schoolbook sous 40 mots (feuilles de Karatsuba) |
| `runtime.memmove` | `9,14 s` | **2,04 %** | `9,14 s` | **2,04 %** | Copies (`copy` dans `fermat.Shift`, `invTransform`, `Mul`/`Sqr`) |
| `bigfft.fermat.Shift` | `8,24 s` | **1,84 %** | `43,41 s` | **9,68 %** | Décalages modulaires dans `ShiftHalf` et `invTransform` |
| `runtime.futex` | `5,99 s` | **1,34 %** | `5,99 s` | **1,34 %** | Contention d'ordonnancement / verrous / `WaitGroup` |
| `bigfft.(*cacheKeyBuilder).writeUint64` | `4,69 s` | **1,05 %** | `4,69 s` | **1,05 %** | Hachage FNV-1a octet par octet pour 0 hit sur le chemin matriciel |
| `runtime.scanObject` | `2,56 s` | **0,57 %** | `6,64 s` | **1,48 %** | Balayage GC d'objets contenant des pointeurs (`[]fermat`, `[]nat`, fermetures) |
| `bigfft.executeReconstruction.func1` | `1,21 s` | **0,27 %** | `64,20 s` | **14,32 %** | Papillons FFT (`ShiftHalf` + `Sub` + `Add`) |
| `bigfft.(*PolValues).invTransform` | `0,28 s` | **0,06 %** | `32,35 s` | **7,21 %** | Coût cumulé incluant la division séquentielle par $K$ (`Shift(-k)` + `copy`) |
| `memory.(*GCController).End` | `0,01 s` | **0,00 %** | `2,89 s` | **0,64 %** | `runtime.GC()` + `ReadMemStats` exécutés à la sortie de chaque calcul |

### 2.2 Benchmarks et profils d'allocations mesurés en direct (`go1.26.1 linux/amd64`, 2 vCPU)

Les mesures ci-dessous ont été exécutées sur l'arbre propre à la révision `42fbb06` (`go test -benchmem -count=3 -benchtime=1x ./internal/fibonacci/`) :

| Calculateur / Taille | Échantillon 1 (à froid) | Échantillons chauds (2 & 3) | Constat critique |
|---|---|---|---|
| `FastDoubling/100K` | `1,25 ms` / `785 320 B` / `124 allocs` | `0,86` & `0,84 ms` / `40,8`–`97,1 KiB` / `43`–`58 allocs` | Réchauffe les pools `bigfft` bien que `100K` n'utilise jamais la FFT |
| `FastDoubling/1M` | `15,63 ms` / `1 844 344 B` / `92 allocs` | `15,20` & `14,56 ms` / `976 KiB` / `90`–`91 allocs` | `976 KiB` alloués hors arène (`ReleaseStateWithResult` + `CalculateSmall`/FFT non atteinte) |
| `FastDoubling/10M` | `122,10 ms` / `28 916 704 B` / `13 498 allocs` | `122,99` & `123,67 ms` / `16 333 KiB` / **`13 474`–`13 484 allocs`** | **13 480 objets/appel** et **16,3 Mio/appel** à chaud malgré arène + bump + cache |
| `MatrixExp/10M` | `510,57 ms` / `126 639 112 B` / `36 570 allocs` | `291,32` & `282,20 ms` / `51,4`–`53,6 Mio` / `15 853`–`15 902 allocs` | Explosion à froid (`126,6 Mio`) et débordements massifs à chaud (`53,6 Mio`) |
| `FFTBased/10M` | `129,86 ms` / `30 191 496 B` / `20 069 allocs` | `119,14` & `146,47 ms` / `30,2 Mio` / `20 151`–`20 167 allocs` | Sans `cachedState`, réalloue `30,2 Mio` à chaque appel (presque le double de `FastDoubling`) |
| `GMPCalculator/1M` (`-tags gmp`) | `30,14 ms` / **`8 544 792 B`** / `85 allocs` | `17,65` & `7,82 ms` / `180 464 B` / `14 allocs` | Paie `8,36 Mio` de `PreWarmPools` `bigfft` à l'appel 1 alors que GMP n'utilise pas `bigfft` |
| `GMPCalculator/10M` (`-tags gmp`) | `186,26 ms` / `1 736 944 B` / `14 allocs` | `154,39` & `212,72 ms` / `1 736 944 B` / `14 allocs` | Plus lent que `FastDoubling` (`123 ms`) faute de parallélisme et à cause des copies `mpz_set`/`Bytes` |

Les profils mémoire dédiés (`go test -memprofile` sur 2 itérations `-benchtime=1x`) décomposent exactement ces allocations :

1. **`FastDoubling/10M` — `alloc_space` total `89,99 Mo` et `alloc_objects` total `19 241` (`8 305` hors harnais)** :
   - `bigfft.PreWarmPools` : **`45,89 Mo` (`50,99 %`)** — dont `24 Mio` alloués dans `fermatPools[7]` (`524 288` mots) alors que la taille maximale utilisée est `113` mots !
   - `bigfft.wordSlicePools` (`init.func9` + `init.func8`) : **`20,25 Mo` (`22,50 %`)**
   - `memory.NewCalculationArena` : `8,28 Mo` (`9,20 %`)
   - `bigfft.(*Poly).IntTo` : **`6,18 Mo` (`6,86 %`)** — réallocation tas systématique à l'étape finale
   - `bigfft.AcquireBumpAllocator` : `3,72 Mo` (`4,13 %`)
   - `math/big.nat.make` + `slices.Grow` : **`3,13 Mo` (`3,47 %`)** — débordement de `T3` / copie résultat
   - `bigfft.executeReconstruction` : **`8 192` objets (`98,64 %` des objets applicatifs)** dus au seul échappement de la fermeture `body`.

2. **`MatrixExp/10M` — `alloc_space` total `189,11 Mo` et `alloc_objects` total `71 626`** :
   - `bigfft.PreWarmPools` : `42,99 Mo` (`22,73 %`)
   - `math/big.nat.make` : **`42,01 Mo` (`22,21 %`)** (dont copies `Set` et produits intermédiaires non pré-dimensionnés)
   - `bigfft.(*TransformCache).putByKey` : **`26,44 Mo` (`13,98 %`)** pour un taux de succès de **0 %** sur calcul isolé
   - `bigfft.wordSlicePools` + `AcquireBumpAllocator` + `(*Poly).IntTo` : `56,17 Mo` (`29,70 %`)
   - `bigfft.(*BumpAllocator).Alloc` (repli sur le tas) : **`8,71 Mo` (`4,61 %`)**
   - `bigfft.executeReconstruction` : **`65 536` objets (`91,50 %` de tous les objets alloués)**.

### 2.3 Mesures CLI de bout en bout (Binaire PGO)

#### Impact mesuré du contrôle GC en exécution concurrente (`--algo all`)

Exécution de `fibcalc -n 10000000 -algo all -log-level debug` (puis avec `-gc-control disabled`) :

| Scénario (`N = 10M`, `--algo all`) | Cycles GC pendant le calcul | `FastDoubling` | `FFTBased` | `MatrixExp` |
|---|---|---|---|---|
| `--gc-control auto` (défaut, `nolog` / `quiet`) | **124 à 189 cycles** | `582 ms` | `738 ms` | `1 071 ms` |
| `--gc-control auto` (avec bannière) | **29 à 87 cycles** | `417 ms` | `475 ms` | `825 ms` |
| `--gc-control disabled` | **0 cycle forcé** (GOGC=100 natif) | **`404 ms`** | **`427 ms`** | **`667 ms`** |

À `N = 50 000 000 --algo all -log-level debug`, `--gc-control auto` déclenche **107 à 209 cycles GC** (`MatrixExp`: `5,376 s`). L'option censée désactiver le GC provoque jusqu'à **209 passages complets du ramasse-miettes** parce que le `GOMEMLIMIT` calculé depuis `3 * MemStats.Sys` avant le pic d'allocation étrangle le tas bien en dessous de son volume vivant réel.

#### Impact mesuré du rendu décimal (`N = 10M` en direct et `N = 100M` archivé)

Chronométrage mural du binaire PGO sur `fibcalc -n 10000000 -algo fast` :
- Sans `-d` ni `-c` ni `-o` : **`0,172 s`** (`user 0,211 s`)
- Avec `-d` seul (aucun chiffre imprimé à l'écran) : **`1,733 s` ($\times 10{,}1$)** — soit `1,56 s` de conversion `big.Int.String()` purement gaspillée.
- Avec `-d -o out.txt` : **`2,995 s` ($\times 17{,}4$)** — soit une seconde conversion intégrale payée dans [`writeResult`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/cli/display.go#L383-L407).
- Sur `N = 100 000 000` (archive [`mem-baseline-2026-09.txt`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/docs/audits/mem-baseline-2026-09.txt#L75-L77)) : `fibcalc` (résumé) = `2,1 s` contre `fibcalc -q` (sortie décimale) = **`22,1 s`** ($\approx 20\text{ s}$ de `big.Int.String()` séquentiel pour 20,9 millions de chiffres).

### 2.4 Cartographie des points de friction dans l'architecture

```mermaid
flowchart TD
    CLI["CLI / App: runCalculate / present"] -->|"ANOM-06: result.String() sous -d seul + double appel sous -o"| DISP["cli.DisplayResult et writeResult"]
    CLI -->|"ANOM-07: seuils heuristiques inverses (512 / 224 bits)"| CALC["FibCalculator.CalculateWithObservers"]
    CALC -->|"ANOM-12: ProgressSubject alloue meme si progressChan=nil"| CALC
    CALC -->|"ANOM-05: PreWarmPools inconditionnel (46 Mo dont 33 Mo mal tailles)"| WARM["bigfft.EnsurePoolsWarmed"]
    CALC -->|"ANOM-01: ReadMemStats STW + GOMEMLIMIT=3xSys -> 209 GC + runtime.GC() final"| GC["memory.GCController"]
    GC --> FD["FastDoubling / FFTBased: ExecuteDoublingLoop"]
    GC --> MX["MatrixFramework: ExecuteMatrixLoop"]
    GC --> GMP["GMPCalculator: boucle sequentielle + g.Bytes()"]
    FD -->|"ANOM-01/03: arène 10x sous-utilisee de 50%, slot deborde de 182 mots"| ARENA["CalculationArena"]
    FD -->|"ANOM-01/02: pas final complet (1M+2S) au lieu de 1M (pair) / 2S (impair)"| STEP["DoublingFramework + AdaptiveStrategy"]
    FD -->|"ANOM-11: FFTBased sans cachedState ni parallélisme"| FBC["FFTBasedCalculator"]
    MX -->|"ANOM-08: 21 escapes tas + P1=0 execute + pas de garde ParallelFFTThreshold"| MOPS["matrix_ops.go"]
    MOPS -->|"ANOM-02/08: 0 hit cache (race P2/P5), hash byte-a-byte, BumpAllocator x2 trop petit"| FFTC["bigfft.MulTo / SqrTo / TransformCache"]
    STEP -->|"ANOM-02/04/09/10: body escape (98% allocs), invTransform Shift+copy, noescape absent"| FFT["bigfft: fourierRecursiveUnified / fermat / pool"]
```

---

## 3. Catalogue Détaillé des Anomalies Identifiées (`ANOM-01` à `ANOM-14`)

### `ANOM-01` — Tempête de cycles GC d'urgence, course au pré-chauffage et pauses STW dans `GCController` [Critique]

- **Localisation** : [`internal/fibonacci/memory/gc_control.go`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/fibonacci/memory/gc_control.go#L110-L170), [`internal/bigfft/pool_warming.go`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/bigfft/pool_warming.go#L120-L124), [`internal/fibonacci/calculator.go`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/fibonacci/calculator.go#L270-L279).
- **Mécanisme exact** :
  1. **Étranglement `GOMEMLIMIT` ($3 \times \text{Sys}$)** : Au lancement d'un calcul ($N \ge 10^6$), [`GCController.Begin()`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/fibonacci/memory/gc_control.go#L110-L137) pose `GOGC = -1` puis installe `debug.SetMemoryLimit(3 * startStats.Sys)`. Sur un calcul à froid, `startStats.Sys` vaut ~`4,5 Mio` à `16 Mio` avant l'allocation des arènes et transformées, fixant un plafond souple entre `13 Mio` et `48 Mio`. Or sous `--algo all`, les trois calculateurs concurrents ont besoin d'environ `100 Mio` à $N=10^7$ et `550 Mio` à $N=5\cdot 10^7$. Dès que le tas dépasse cette limite artificielle, le runtime Go déclenche des **GC d'urgence en boucle** (jusqu'à **189 cycles à 10M** et **209 cycles à 50M**), alors même que `GCController` était censé éviter le GC ! De plus, si l'utilisateur avait configuré un `GOMEMLIMIT` plus élevé (ex. `4GiB`), `Begin()` l'écrase à la baisse pendant tout le calcul.
  2. **Condition de course sur `EnsurePoolsWarmed`** : [`EnsurePoolsWarmed`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/bigfft/pool_warming.go#L120-L124) utilise `poolsWarmed.CompareAndSwap(false, true)`. Sous `--algo all`, le premier calculateur entre dans `PreWarmPools`, tandis que les deux suivants retournent **immédiatement** sans attendre la fin du pré-chauffage et lisent un `startStats.Sys` encore minuscule (`4,48 Mio` et `6,58 Mio` observés dans les logs debug contre `31,6 Mio` pour la 3e goroutine).
  3. **Pauses STW via `runtime.ReadMemStats` et `runtime.GC()` synchrone** : `Begin()` et `End()` appellent `runtime.ReadMemStats(...)` **même quand le logger est un `DiscardHandler`** (`--log-level off` par défaut). Or `ReadMemStats` arrête le monde (STW) pour lire les statistiques du tas, suspendant 6 fois les goroutines concurrentes sous `--algo all`. En outre, le dernier `End()` exécute un `runtime.GC()` synchrone (`gc_control.go:161`) qui : (a) est comptabilisé dans la durée d'exécution du dernier calculateur dans `orchestrator.go`, et (b) **vide tous les `sync.Pool` de `bigfft`** entre deux calculs consécutifs en mode TUI, benchmarks ou calibration.
- **Impact mesuré** : +23,7 % sur `MatrixExp/10M` (`825 ms` avec `auto` contre `667 ms` avec `disabled`), jusqu'à 209 cycles GC à $5 \cdot 10^7$, et ~46 % d'allocations supplémentaires à la reprise dans les pools purgés.

### `ANOM-02` — Sous-dimensionnement d'un facteur > 2 de `EstimateBumpCapacity` et divergence `k=15` vs `k=16` [Critique]

- **Localisation** : [`internal/bigfft/bump.go`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/bigfft/bump.go#L209-L244), [`internal/bigfft/fft.go`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/bigfft/fft.go#L196-L207), [`internal/bigfft/fft_core.go`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/bigfft/fft_core.go#L72-L127), [`internal/fibonacci/fft.go`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/fibonacci/fft.go#L135-L147).
- **Mécanisme exact** :
  1. `EstimateBumpCapacity(wordLen)` (ligne 229) calcule `n := wordLen/K + 1` (qui est en réalité la taille de tranche **`m`**, et non le degré des résidus de Fermat **`nWords = valueSize(k, m, 2) >= 2*m + ...`**). La capacité retournée vaut donc environ `2,2 * K * m`, soit **la moitié** des besoins réels de :
     - `fftmulTo` (`fft_core.go:77`) qui alloue `2 * (K + 2) * (nWords + 1)` pour les 2 transformées directes + `8 * nWords` pour `MulWithBump` + `3 * (nWords + 1)` pour `InvTransformWithBump`, soit environ **`4 * K * m`** mots ;
     - `executeDoublingStepFFT` (`fft.go:135`) qui alloue `2 * (K + 2) * (nWords + 1)` $\approx$ `4 * K * m` mots pour transformer `FK` et `FK1`.
     *(Si `FastDoubling/10M` échappe par hasard au débordement à $N=10^7$, c'est uniquement parce que `prepareStateForN` à `fastdoubling.go:350` passe `2 * wordsNeeded` au lieu de `2 * fk1Words`, faisant basculer `k` dans le palier supérieur `k=12` au lieu de `k=11` — un hasard numérique qui échoue dès que `2 * wordsNeeded` reste dans le même palier `k`, par ex. à $N = 21{,}5\cdot 10^6$ ou $N = 48\cdot 10^6$.)*
  2. Au-delà de `600 << 20` bits (`629 145 600` bits), [`EstimateBumpCapacity`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/bigfft/bump.go#L223-L225) plafonne `k` à `len(fftSizeThreshold)-1 = 15` (`K = 32768`) tandis que [`fftSize`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/bigfft/fft.go#L256-L262) et [`GetFFTParams`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/bigfft/fft.go#L198-L204) utilisent `k = 16` (`K = 65536`).
- **Preuve mesurée** : `8,71 Mio` alloués directement sur le tas dans `(*BumpAllocator).Alloc` (4,61 % de l'espace alloué de `MatrixExp/10M` sous `pprof`).

### `ANOM-03` — Moitié d'arène dormante et débordement systématique à la dernière étape (`CalculationArena` & `(*Poly).IntTo`) [Critique]

- **Localisation** : [`internal/fibonacci/fastdoubling.go`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/fibonacci/fastdoubling.go#L292-L359), [`internal/fibonacci/memory/arena.go`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/fibonacci/memory/arena.go#L31-L43), [`internal/bigfft/fft_poly.go`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/bigfft/fft_poly.go#L109-L138).
- **Mécanisme exact** :
  - `NewCalculationArena(n)` alloue un bloc contigu de `10 * wordsNeeded` mots (`arenaTotalWords`), mais [`prepareStateForN`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/fibonacci/fastdoubling.go#L336-L345) ne pré-dimensionne chacun des 5 slots (`FK`, `FK1`, `T1`, `T2`, `T3`) qu'à `1 * wordsNeeded` mots — laissant **`5 * wordsNeeded` (50 % de l'arène) totalement inutilisés**, bien que `PreSizeFromArena` utilise un découpage 3-indices `buf[off : off+w : off+w]` qui empêche tout slot de croître sans réallouer sur le tas !
  - Or, à l'étape finale de $F(10\text{M})$, `wordsNeeded = 108 476` mots, alors que [`(*Poly).IntTo`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/bigfft/fft_poly.go#L110-L113) exige `length = len(p.A)*p.M + 1 + len(p.A[na-1]) = 2048*53 + 1 + 113 = 108 658` mots — soit **182 mots de plus que `wordsNeeded`** !
  - En conséquence, `cap(dst) >= length` échoue sur les **trois destinations (`T3`, `T1`, `T2`)** à l'étape la plus grande, déclenchant 3 allocations neuves sur le tas (`6,18 Mio` dans `IntTo` + `1,08 Mio` dans `slices.Grow` + `2,05 Mio` dans `math/big.nat.make` sous `pprof` pour `FastDoubling/10M`) tandis que `4,14 Mio` restent intacts et inutilisés dans l'arène.
- **Note historique (`ADR-0009 R4`)** : `ADR-0009 R4` avait abaissé le facteur global de `15` à `10`, précisément sans augmenter la taille remise à chaque slot, perpétuant cette perte sèche de 50 % de l'arène.

### `ANOM-04` — Échappement systématique sur le tas de la fermeture `body` dans `executeReconstruction` [Haute]

- **Localisation** : [`internal/bigfft/fft_recursion.go`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/bigfft/fft_recursion.go#L246-L258), confirmé par l'analyse d'échappement (`task-114.log:121` : `executeReconstruction.func1 escapes to heap`).
- **Mécanisme exact** : La fonction locale `body := func(lo, hi int, t1, t2 fermat) { ... }` capture `dst1`, `dst2` et `ω2shift` et est appelée à la fois par le chemin séquentiel (L256) et par la goroutine worker (L296). Le compilateur Go alloue la fermeture sur le tas à **chaque appel de `executeReconstruction`**, soit $2^{k-1} - 1$ fois par transformée (`1 023` appels par transformée à $k=11$, `4 095` à $k=13$), même lorsque le chemin séquentiel est pris à 100 % pour $K < 2^{16}$ mots.
- **Preuve mesurée** : `executeReconstruction` représente **`8 192` objets sur `8 305` (`98,64 %` des objets applicatifs)** dans `FastDoubling/10M` et **`65 536` objets (`91,50 %`)** dans `MatrixExp/10M`, alimentant directement `runtime.scanObject` (`6,64 s` dans `default.pgo`).

### `ANOM-05` — Ciblage erroné et déclenchement prématuré de `PreWarmPools` [Haute]

- **Localisation** : [`internal/bigfft/memory_est.go`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/bigfft/memory_est.go#L23-L85), [`internal/bigfft/pool_warming.go`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/bigfft/pool_warming.go#L52-L124), [`internal/fibonacci/calculator.go`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/fibonacci/calculator.go#L270).
- **Mécanisme exact** :
  1. **Mauvaises classes de taille dans `EstimateMemoryNeeds`** : Pour $N = 10^7$ (`wordLen = 108 476`), `memory_est.go:48-49` demande `MaxFermatSize = 524 288` mots (soit 6 tampons de `4 Mio` = **`24 Mio`** dans `fermatPools[7]`) alors que les vrais résidus Fermat valent `n+1 = 113` mots (classe `128`) ! Même erreur pour `MaxNatSliceSize` / `MaxFermatSliceSize` (`16 384` $\to$ classe `32 768`, `9 Mio`, contre `K = 2 048`). Sur `45,89 Mio` pré-alloués à $N=10^7$, **plus de `33 Mio` (`72 %`) dorment dans des seaux jamais lus**. À $N = 10^8$, `fermatPools[8]` gaspille jusqu'à **`96 Mio`**.
  2. **Déclenchement inconditionnel hors FFT** : [`FibCalculator.CalculateWithObservers`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/fibonacci/calculator.go#L270) appelle `bigfft.EnsurePoolsWarmed(n)` dès `n > 93`, y compris pour `GMPCalculator` (qui n'utilise pas `bigfft` : `+8,36 Mio` sur `GMPCalculator/1M`), pour `FastDoubling` à $n \le 1{,}44 \cdot 10^6$ (`+745 Kio` sur `FastDoubling/100K`), et pour `MatrixExp` à $n \le 1{,}77 \cdot 10^6$.
  3. **Verrouillage irréversible (`poolsWarmed`)** : Un premier appel sur un petit indice (`n = 1 000`) fige définitivement `poolsWarmed = true`, empêchant tout réchauffage utile sur un calcul ultérieur plus grand dans une session TUI ou de calibration.

### `ANOM-06` — Conversions décimales superflues, dupliquées et sous-tamponnées [Haute]

- **Localisation** : [`internal/cli/display.go`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/cli/display.go#L132-L182), [`internal/cli/display.go`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/cli/display.go#L233-L254), [`internal/cli/display.go`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/cli/display.go#L383-L407), [`internal/app/calculate.go`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/app/calculate.go#L202-L222).
- **Mécanisme exact** :
  1. **Conversion complète inutile sous `-d` sans `-c`** (`display.go:240-242`) : `if details || showValue { resultStr = result.String() }`. Même lorsque `-c` n'est pas passé, tout l'entier est converti en base 10 via la division quadratique/sous-optimale `math/big.nat.itoa` uniquement pour lire `len(resultStr)` et les 7 premiers chiffres de `scientificNotation` !
  2. **Double conversion sous `-d -o`** (`calculate.go:211-213` + `display.go:388`) : `DisplayResult` convertit `result.String()` et jette la chaîne ; `WriteResultToFile` $\to$ `writeResult` rappelle `result.String()` une deuxième fois.
  3. **Copie sur le tas de la chaîne entière dans `scientificNotation`** (`display.go:162, 169`) : `mant := []byte(digits)` alloue et copie jusqu'à `20,9 Mio` d'octets pour en lire 8, puis `strings.TrimRight(string(rest[1:]), "0")` recrée une copie `string` de ~`20,9 Mio` si le 8e chiffre vaut `'5'`.
  4. **Tampon de 4 Kio dans `writeResult` / `writeLastDigits`** (`display.go:363, 384`) et absence de conversion décimale diviser-pour-régner parallèle (`math/big` prend ~`20 s` à $N=10^8$).
- **Preuve mesurée** : `0,172 s` (sans `-d`) $\to$ `1,733 s` (`-d` seul) $\to$ `2,995 s` (`-d -o`) à $N = 10^7$.

### `ANOM-07` — Inversion de polarité des heuristiques matérielles et seuil FFT conservateur [Haute]

- **Localisation** : [`internal/config/thresholds.go`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/config/thresholds.go#L64-L95), [`internal/config/thresholds.go`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/config/thresholds.go#L105-L142), [`internal/fibonacci/constants.go`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/fibonacci/constants.go#L47-L95).
- **Mécanisme exact** :
  - Sans profil de calibration, `ApplyAdaptiveThresholds` baisse `Threshold` lorsque le nombre de cœurs augmente : `2048` bits (5–8 cœurs), `1024` bits (9–16 cœurs), **`512` bits** ($> 16$ cœurs, et même moins avec AVX2/AVX-512), et abaisse `StrassenThreshold` à **`224`–`256` bits** dès 4 cœurs !
  - Or les mesures consignées dans [`docs/CALIBRATION.md`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/docs/CALIBRATION.md#L191-L209) montrent l'exact inverse : à `512` bits, le parallélisme est **15× plus lent** que le séquentiel (`1,6 µs` vs `0,11 µs`) ; le croisement réel se situe à **`16 384`–`32 768` bits** (car la contention de réveil de 3 goroutines augmente avec le nombre de cœurs/sockets). À `256` bits, Strassen est **1,65× plus lent** que le classique (`0,54 µs` vs `0,33 µs`), le croisement étant à **`1 024` bits**.
  - Symétriquement, `DefaultFFTThreshold = 500 000` bits (`constants.go:74`, `460 000`–`500 000` dans `thresholds.go`) se situe **4,3× au-dessus** du croisement réel de `bigfft` (`1 800` mots = `115 200` bits, où `bigfft` bat déjà `math/big` de `1,25×`–`1,69×` d'après [`CALIBRATION.md`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/docs/CALIBRATION.md#L204-L209)). Par suite, `FastDoubling` à $N = 10^6$ reste bloqué dans `math/big` Karatsuba (`FK1` max = `347 121` bits $< 480 000$) et n'engage jamais la FFT, même lorsque l'étape `executeDoublingStepFFT` économise en plus 2 transformées sur 7 !

### `ANOM-08` — Inefficacités du chemin matriciel, échappements tas et coût à perte de `TransformCache` [Haute]

- **Localisation** : [`internal/fibonacci/matrix_framework.go`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/fibonacci/matrix_framework.go#L70-L85), [`internal/fibonacci/matrix_ops.go`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/fibonacci/matrix_ops.go#L109-L280), [`internal/bigfft/fft_cache.go`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/bigfft/fft_cache.go#L204-L261).
- **Mécanisme exact** :
  1. **Absence de garde `ParallelFFTThreshold`** (`matrix_framework.go:72, 80`) : `inParallel` reste `true` lorsque les entrées matricielles dépassent `FFTThreshold`, lançant 4 ou 7 appels `bigfft` concurrents qui s'étouffent sur le sémaphore `bigfft` (`NumCPU()`).
  2. **21 échappements par itération dans `matrix_ops.go`** (`task-114.log`) : prendre `&a2`, `&b2`, `&d2`, `&bAd`, `&p1..&p7`, `&ae..&dh` et allouer les tranches `[]squaringTask` / `[]multiplicationTask` fait échapper toutes les variables locales et descripteurs sur le tas à chaque pas, puis `errgroup` alloue 1 closure par tâche.
  3. **Travail algébrique redondant** :
     - Dans `multiplyMatrixStrassen`, pour toute puissance de $Q$, $S_2 = A_{21} + A_{22} - A_{11} = F(r) + F(r-1) - F(r+1) \equiv 0$, donc `P1 = S2 * S6` est un produit par zéro systématiquement planifié, vérifié et exécuté à chaque bit à `1`.
     - Dans `squareSymmetricMatrix`, `b*(a+d)` est calculé par une multiplication générale de grands opérandes alors que pour toute matrice $Q^k$, $a - d = b \implies b(a+d) = (a-d)(a+d) = a^2 - d^2$ (obtenu par une simple soustraction des deux carrés déjà calculés `a²` et `d²` !).
     - En mode exponentiation binaire, le premier bit à `1` de `n-1` multiplie `res = I` par `p` inutilement, et au dernier bit (`i == numBits-1`) `multiplyMatrices` calcule les 4 coefficients de `res` (`7` ou `8` produits) alors que seul `res.a = res.a*p.a + res.b*p.c` (2 produits) est lu !
  4. **Contention et coût nul du `TransformCache`** : Dans `Strassen`, `m1.a` ($=S_1$) apparaît dans `P2` et `P5`, et `m1.d` ($=S_3$) dans `P4` et `P7` — mais comme `executeTasks` exécute `P1..P7` en parallèle, les deux lectures ratent le cache simultanément (`0` hit, `27` misses mesurés à $N=10^7$), payant `4,69 s` dans `writeUint64` (FNV-1a octet par octet dans `default.pgo`) et `26,44 Mo` de copies profondes dans `putByKey` sans aucun gain sur un appel unique.

### `ANOM-09` — Surcoût d'interface assembleur et passes mémoire redondantes dans `fermat.go` et `arith_decl.go` [Moyenne]

- **Localisation** : [`internal/bigfft/arith_decl.go`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/bigfft/arith_decl.go#L56-L83), [`internal/bigfft/fermat.go`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/bigfft/fermat.go#L84-L140), [`internal/bigfft/fermat.go`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/bigfft/fermat.go#L350-L377).
- **Mécanisme exact** :
  1. Les six déclarations `//go:linkname` sans corps de `arith_decl.go` omettent `//go:noescape` (alors que `math/big/arith_decl.go` le pose explicitement sur `addVV`, `subVV`, `lshVU`, `rshVU`, `addMulVVWW`).
  2. `arith_decl.go` se lie aux wrappers historiques `math/big.shlVU` et `math/big.addMulVVW` (qui sont eux-mêmes de simples fonctions Go appelant respectivement `lshVU` et `addMulVVWW`, empêchant l'inlining direct sans saut intermédiaire).
  3. [`fermat.Shift`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/bigfft/fermat.go#L84-L140) effectue deux parcours complets de `z` (`copy` puis `shlVU(z, z, uint(kb))`), et appelle `shlVU` même lorsque `kb == 0` (cas fréquent, puisque dans `executeReconstruction` `i == 0` correspond à `k = 0` — et pourtant `ShiftHalf(dst2[i], 0, t2)` est appelé quand même !).
  4. [`basicSqr`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/bigfft/fermat.go#L368-L376) appelle deux fois `addVW` par mot diagonal (`z[2*i:2*i+1]` puis `z[2*i+1:2*n]`) avec retenue en cascade $O(n)$ au lieu d'une passe linéaire simple avec retenue cumulée sur `bits.Add`.

### `ANOM-10` — Copies et séquentialité dans `invTransform`, `PolValues.mul`/`sqr` et `allocFermatSlice` [Moyenne]

- **Localisation** : [`internal/bigfft/fft_poly.go`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/bigfft/fft_poly.go#L346-L355), [`internal/bigfft/fft_poly.go`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/bigfft/fft_poly.go#L591-L632), [`internal/bigfft/bump.go`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/bigfft/bump.go#L114), [`internal/bigfft/bump.go`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/bigfft/bump.go#L162).
- **Mécanisme exact** :
  1. Dans [`invTransform`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/bigfft/fft_poly.go#L350-L355), la normalisation par $1/K = 2^{-k} \pmod{2^{nW}+1}$ appelle `u.Shift(p[i], -int(k))` puis `copy(p[i], u)` pour les $K$ résidus (`32,35 s` cum dans `default.pgo`) — **entièrement séquentiellement sur 1 cœur**, avec passage par un décalage à gauche de $(2nW - k)$ bits + `copy` + `subVV` + `norm`, alors que $k < 64$ (1 mot !) permet une simple division à droite `rshVU` sur place sans tampon `u` ni `copy`, parallélisable comme `executeReconstruction` !
  2. Dans `PolValues.mul` / `sqr` (`fft_poly.go:591-594, 628-631`), chaque produit Fermat fait `z := buf.Mul(...)` (qui, pour $n \ge 30$, appelle `zi.Mul(&xi, &yi)` puis `z.reduce`) suivi d'un `copy(r.Values[i], z)` inutile alors que `r.Values[i]` pourrait recevoir directement `reduce` ou l'opération en place.
  3. Dans `BumpAllocator.allocFermatSlice` (`bump.go:162`), `fermats = make([]fermat, count)` alloue sur le tas une tranche contenant $K$ pointeurs (qui sont ensuite balayés par `runtime.scanObject`) au lieu de passer par `acquireFermatSlice(count)`. De même `BumpAllocator.Alloc` exécute `clear(slice)` alors que `transform` (`fft_poly.go:270-273`) peut effacer uniquement `input[i][len(p.A[i]):]` ou ne garder que les index $i \ge \text{len}(p.A)$.

### `ANOM-11` — Parité manquante de `FFTBasedCalculator` (`cachedState` et parallélisme FFT) [Moyenne]

- **Localisation** : [`internal/fibonacci/fft_based.go`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/fibonacci/fft_based.go#L25-L70).
- **Mécanisme exact** : Contrairement à `FastDoublingCalculator`, `FFTBasedCalculator` ne possède pas de `cachedState atomic.Pointer[CalculationState]` (donc `GCController` purge son `statePool` à chaque calcul : `30,2 Mio` alloués à chaque appel à `10M` contre `16,3 Mio` pour `FastDoubling`) et force `useParallel = false` à la ligne 64, l'empêchant de paralléliser les 3 transformées inverses au-delà de `ParallelFFTThreshold` (`5M` bits). À $N = 100\text{M}$, cela explique l'écart de `+40,8 %` contre `FastDoubling` (`272,0 ms` vs `193,2 ms` dans `bench-scale-2026-09.txt`).

### `ANOM-12` — Surcoûts hors noyau : `calculateSmall`, `NewProgressSubject`, `metrics.Compute` et TUI STW [Moyenne]

- **Localisation** : [`internal/fibonacci/calculator.go`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/fibonacci/calculator.go#L148-L155), [`internal/fibonacci/calculator.go`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/fibonacci/calculator.go#L296-L310), [`internal/metrics/indicators.go`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/metrics/indicators.go#L103-L136), [`internal/tui/commands.go`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/tui/commands.go#L105-L118).
- **Mécanisme exact** :
  - `Calculate(...)` alloue systématiquement `progress.NewProgressSubject()` même quand `progressChan == nil`.
  - `calculateSmall(n)` (`n <= 93`) boucle sur `big.Int.Add` dans le tas au lieu de deux `uint64` sur registres (`a, b = b, a+b`) suivis d'un unique `new(big.Int).SetUint64(b)` (0 allocation intermédiaire).
  - `metrics.digitalRoot` alloue `tmp = new(big.Int).Sub(x, 1)` (copie de `20,9 Mio` bits à $F(10^8)$ !) et fait `Mod(tmp, 9)` au lieu d'exploiter $2^{64} \equiv 4 \pmod 9$ sur les mots `x.Bits()` en 0 allocation. `lastNDigits(x, 20)` fait une division multi-mots complète `Mod(x, 10^20)` sur `result`.
  - `sampleMemStatsCmd()` dans le TUI appelle `runtime.ReadMemStats(&ms)` toutes les 500 ms en provoquant une pause STW périodique pendant le calcul.

### `ANOM-13` — Biais méthodologique de `--calibrate` et plage obsolète de calibration Strassen [Moyenne]

- **Localisation** : [`internal/calibration/calibration.go`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/calibration/calibration.go#L190-L256), [`internal/calibration/adaptive.go`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/calibration/adaptive.go#L114-L117).
- **Mécanisme exact** :
  - `RunCalibration` exécute **1 seul essai** par seuil sur `CalibrationN = 10_000_000` **sans chauffe préalable** et **avec affichage de barre de progression terminal concurrente** (`go progressDisplay(...)`), ce qui rend l'échantillon 1 artificiellement plus lent (coût de pré-chauffage et I/O terminal), puis écrit dans le profil les heuristiques statiques pour `OptimalFFTThreshold` et `OptimalStrassenThreshold` avec `Confidence: 1.0`.
  - `GenerateQuickStrassenThresholds()` ne teste que `{192, 256, 384, 512}` bits — entièrement en dessous du vrai point de croisement (~`1 024` bits) et du seuil par défaut (`3 072` bits).

### `ANOM-14` — PGO périmé et inefficacités des modes spécialisés (`GMPCalculator` et `FastDoublingMod`) [Basse]

- **Localisation** : [`cmd/fibcalc/default.pgo`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/cmd/fibcalc/default.pgo), [`internal/fibonacci/calculator_gmp.go`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/fibonacci/calculator_gmp.go#L76-L153), [`internal/fibonacci/modular.go`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/fibonacci/modular.go#L44-L70).
- **Mécanisme exact** :
  - `default.pgo` date du `2026-07-07` (`go1.26` avant extraction de `fermat.reduce` et suppression du paquet `threshold`).
  - `GMPCalculator` exécute des copies `a.Set(t1)`, `b.Set(t2)` à chaque itération au lieu d'échanger les pointeurs `*gmp.Int` (`a, t1 = t1, a`), sérialise le résultat final via `g.Bytes()` (allouant un tableau d'octets big-endian temporaire puis le re-parsant mot par mot dans `big.Int.SetBytes`), et n'offre pas d'accès direct à `mpz_fib_ui` de `libgmp` (qui calcule en deux carrés sans copies intermédiaires).
  - `FastDoublingMod` réalise 3 divisions euclidiennes `Mod` par itération (dont `t1.Mod(t1, m)` sur un simple `2*fk1 - fk` qui tient dans `[-m, 2m)` et se réduit par une seule addition/soustraction conditionnelle !), copie via `Set()` au lieu de permuter les pointeurs, et ne dispose d'aucun chemin `uint64` pour $K \le 18$ (mod $10^K < 2^{60}$).

---

## 4. Spécification des Exigences Produit d'Optimisation (`REQ-PERF-01` à `REQ-PERF-12`)

### `REQ-PERF-01` [P0 — Critique] — Spécialisation du dernier pas et préfixe `uint64` dans `DoublingFramework` et `MatrixFramework`

- **Anomalies traitées** : Coût dominant des étapes finales (~66,7 % du travail en modèle géométrique).
- **Spécification technique** :
  1. **Court-circuit de l'étape finale (`i == 0`) dans `DoublingFramework.ExecuteDoublingLoop`** ([`doubling_framework.go`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/fibonacci/doubling_framework.go#L135-L168)) :
     Lorsque `i == 0`, seul $F(n)$ est requis (`F(n+1)` est jeté immédiatement après). L'étape est spécialisée selon la parité de `n` :
     - **Si `n&1 == 0` ($n = 2k$, $k$ en cours)** : calculer uniquement $F(2k) = F(k) \cdot (2F(k+1) - F(k))$ via **1 seule multiplication** (`T1 = 2*FK1 - FK`, `T3 = strategy.Multiply(T3, FK, T1, opts)`), économisant les 2 carrés `FK^2` et `FK1^2` (sur `bigfft`, passage de **5 transformées + 3 produits point à point** à **3 transformées + 1 produit point à point**).
     - **Si `n&1 == 1` ($n = 2k+1$)** : calculer $F(2k+1) = F(k+1)^2 + F(k)^2$ via **2 carrés uniquement** (économisant le produit général `FK * FK1` ; sur `bigfft`, passage de 5 à **4 transformées**, avec 2 carrés point à point au lieu de 3 opérations).
  2. **Préfixe `uint64` dans `ExecuteDoublingLoop`** : pour les premiers bits où l'indice courant $k \le 92$ (tant que $F(k+1) < 2^{64}$), maintenir `(u, v) = (F(k), F(k+1))` en registres `uint64` purs avant d'initialiser `s.FK`/`s.FK1`, supprimant les 7 premières itérations de `big.Int` et `progress.ReportStepProgress`.
  3. **Optimisations d'extrémité dans `MatrixFramework.ExecuteMatrixLoop`** ([`matrix_framework.go`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/fibonacci/matrix_framework.go#L63-L93)) :
     - Au premier bit à `1` de `n-1`, copier/échanger `res = p` directement au lieu de multiplier par la matrice identité `I` (gain net de 7 ou 8 produits).
     - Au dernier bit (`i == numBits - 1`, toujours à `1`), ne calculer que le coefficient retourné `res.a = res.a*p.a + res.b*p.c` via **2 multiplications** au lieu d'un produit matriciel complet (7 ou 8 multiplications).
- **Gain attendu** : **$-35\,\%$ à $-45\,\%$** sur `FastDoubling` / `FFTBased` pour $n$ pair (`100K`, `1M`, `10M`, `100M`) et **$-15\,\%$ à $-22\,\%$** pour $n$ impair ; **$-25\,\%$ à $-35\,\%$** sur `MatrixExp`.
- **Critères d'acceptation (`AC`)** :
  - `TestFibonacciGolden`, `TestCassinisIdentity_PropertyBased` et `FuzzFastDoublingConsistency` passent à 100 % pour indices pairs et impairs.
  - `benchstat` A/B double ordre montre une amélioration significative sans régression $> 5\,\%$ à aucune taille.

### `REQ-PERF-02` [P0 — Haute] — Récurrence de doublement rapide en deux carrés par bit (GMP / Takahashi 2000)

- **Anomalies traitées** : Coût intrinsèque de la formulation à 3 produits (`FAST_DOUBLING.md` § *Against the two-squaring formulations*).
- **Spécification mathématique et technique** :
  - Remplacer l'invariant de boucle $(F(k), F(k+1))$ par $(a, c) = (F(k), F(k-1))$ (ou formule équivalente de Takahashi) depuis le premier bit significatif de $n$ :
    - Pour tout bit intérieur $i \ge 1$ (avant consommation du bit `i`) :
      $$F(2k-1) = a^2 + c^2, \qquad F(2k+1) = 4a^2 - c^2 + 2(-1)^k, \qquad F(2k) = F(2k+1) - F(2k-1)$$
      où le signe $(-1)^k$ est connu sans allocation par le bit précédent `(n >> (i+1)) & 1`.
    - Seuls **2 carrés** (`sa = a^2`, `sc = c^2`) sont calculés par bit intérieur (sur `bigfft` : **2 transformées directes + 2 carrés point à point + 2 transformées inverses = 4 transformées** au lieu de 5, et chaque carré économise les opérations générales).
    - Au dernier bit (`i == 0`) :
      - si `n&1 == 0` : $F(2k) = a(a + 2c)$ (**1 produit**);
      - si `n&1 == 1` : $F(2k+1) = (2a - c)(2a + c) + 2(-1)^k$ (**1 produit** unifié, validé dans [`FibPolyglotte/go/audit.md` § 7.1](file:///home/antigravity/agbruneau/Fibonacci/FibPolyglotte/go/audit.md#L196) sur `F(999999)` avec $-15{,}6\,\%$).
- **Condition d'arbitrage et garde** : Comme la boucle à 2 carrés réduit la parallélisation inter-opérations de 3 voies à 2 voies sous le seuil FFT, `REQ-PERF-02` doit être mesurée **contre `REQ-PERF-01`** par `benchstat` A/B double ordre (1 thread et multi-cœurs) à $N \in \{10^5, 10^6, 10^7, 10^8\}$ ; elle n'est adoptée sur la branche sous-FFT que si elle bat `REQ-PERF-01` sur les deux régimes (ou activée sélectivement sur la branche FFT / mono-thread où les 4 transformées dominent sans contention).
- **Critères d'acceptation (`AC`)** : Mesure A/B archivée dans `docs/audits/`, couverture des cas limites (impair/pair, petit $n$, annulation de contexte) intacte.

### `REQ-PERF-03` [P0 — Critique] — Assainissement de `GCController`, barrière de pré-chauffage et lectures mémoire sans STW

- **Anomalies traitées** : `ANOM-01`, `ANOM-12` (volet STW TUI).
- **Spécification technique** :
  1. **Plancher sûr de `GOMEMLIMIT` dans [`GCController.Begin()`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/fibonacci/memory/gc_control.go#L110-L137)** :
     - Injecter l'estimation mémoire calculée (ou la passer à `NewGCController` sans casser la contrainte d'import `memory → fibmath`) afin que le filet de sécurité soit borné inférieurement :
       $$\text{safeLimit} = \max\left(3 \times \text{MemStats.Sys},\; 2 \times \text{EstimateMemoryUsage}(n).\text{TotalBytes}\right)$$
     - **Règle de monotonie** : si `gcSavedMemLimit > 0` (l'utilisateur ou le conteneur a déjà configuré un `GOMEMLIMIT` strict) et `safeLimit > gcSavedMemLimit`, **ne pas relever** la limite utilisateur ; et si `gcSavedMemLimit > safeLimit`, ne pas l'abaisser inutilement sous la limite système configurée.
  2. **Élimination des pauses STW** : Remplacer `runtime.ReadMemStats` par `runtime/metrics.Read` (`/memory/classes/heap/objects:bytes`, `/memory/classes/total:bytes`, `/gc/cycles/total:gc-cycles`, sans STW) dans `GCController` et dans [`sampleMemStatsCmd`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/tui/commands.go#L106-L118). Ne lire ces métriques dans `GCController` **que** si `gc.logger.Enabled(context.Background(), slog.LevelDebug)` est vrai (0 coût lorsque `--log-level=off`, tout en conservant `gc_cycles` pour les tests et `--log-level=debug`).
  3. **Barrière de synchronisation sur `EnsurePoolsWarmed`** : remplacer `CompareAndSwap` non bloquant par un mutex léger ou `sync.Once`-like avec réévaluation monotone (`warmedMaxN`), garantissant qu'aucune goroutine sœur d'`--algo all` ne lit le tas avant la fin du pré-chauffage ni ne pose un `GOMEMLIMIT` prématuré.
  4. **Suppression du `runtime.GC()` destructeur en mode mono-calcul ou cache préservé** : lorsque `FastDoubling`/`FFTBased` préservent leurs états dans des slots GC-immunes, éviter de déclencher `runtime.GC()` dans `GCController.End()` quand `n` ou le mode d'exécution n'en tire pas bénéfice (ou rendre le GC final explicite uniquement lorsque le delta d'allocation dépasse le seuil de rétention), afin de ne plus purger les 33 `sync.Pool` de `bigfft` entre deux calculs TUI ou de calibration.
- **Gain attendu** : **0 cycle GC** pendant le calcul sous `--algo all` (au lieu de 29–209), **$-20\,\%$ à $-35\,\%$** sur `MatrixExp` et `--algo all` dès $N \ge 10^7$, suppression totale des micro-gels STW toutes les 500 ms dans le TUI.
- **Critères d'acceptation (`AC`)** :
  - `fibcalc -n 10000000 -algo all -log-level debug` et `fibcalc -n 50000000 -algo all -log-level debug` affichent `gc_cycles=0` pour les trois calculateurs.
  - Les tests existants de `memory/gc_control_test.go` (y compris la restauration exacte de `GOGC` et `GOMEMLIMIT` en concurrence sous `--race` et sur panic) passent intégralement.

### `REQ-PERF-04` [P0 — Critique] — Dimensionnement exact de `BumpAllocator`, des slots de `CalculationArena` et zéro échappement dans `bigfft`

- **Anomalies traitées** : `ANOM-02`, `ANOM-03`, `ANOM-04`, `ANOM-10` (volet `allocFermatSlice` et `AllocUnsafe`).
- **Spécification technique** :
  1. **Formule exacte de [`EstimateBumpCapacity`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/bigfft/bump.go#L209-L244)** :
     - Utiliser directement `k, m := GetFFTParams(wordLen + 2)` (supportant `k = 16` sans troncature à `k = 15`) et `nWords := valueSize(k, m, 2)`.
     - Exprimer séparément ou paramétrer la capacité exacte :
       - pour `executeDoublingStepFFT` : $2 \cdot (2^k + 2) \cdot (n_{\text{Words}} + 1)$ mots ;
       - pour `fftmulTo` : $(2 \cdot 2^k + 7) \cdot (n_{\text{Words}} + 1) + 8 \cdot n_{\text{Words}}$ mots.
     - Marge de sécurité réduite à `+64` mots fixes (plus besoin de marge empirique de 10 % qui sur-alloue sur une formule déjà exacte).
  2. **Utilisation complète de la `CalculationArena`** ([`fastdoubling.go:336-345`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/fibonacci/fastdoubling.go#L336-L345)) :
     - Sans changer le facteur total `×10` d'ADR-0009 R4 (donc **0 octet supplémentaire alloué** !), pré-dimensionner chaque slot (`FK`, `FK1`, `T1`, `T2`, `T3`) à **`2 * wordsNeeded`** mots (puisque $5 \times 2 \cdot \text{wordsNeeded} = 10 \cdot \text{wordsNeeded}$ exactement !).
     - Cela garantit que `cap(dst) = 2 * wordsNeeded > K*m + 1 + (nWords+1)` à l'étape finale pour tout $n$, éliminant 100 % des réallocations tas dans `(*Poly).IntTo`, `Lsh`, `Add`, `Sub`.
  3. **Élimination de l'échappement dans [`executeReconstruction`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/bigfft/fft_recursion.go#L246-L258)** :
     - Extraire `func reconstructRange(dst1, dst2 []fermat, lo, hi, ω2shift int, tmp, tmp2 fermat)` au niveau package, appelée directement sur le chemin séquentiel (`reconstructRange(dst1, dst2, 0, len(dst1), ω2shift, tmp, tmp2)`) et depuis les goroutines workers. Supprime la fermeture échappée sur le tas.
  4. **Poolisation de `[]fermat` et `AllocUnsafe` dans `BumpAllocator`** ([`bump.go:104-168`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/bigfft/bump.go#L104-L168)) :
     - Dans `BumpAllocator.allocFermatSlice`, acquérir `fermats` via `acquireFermatSlice(count)` et retourner une fonction cleanup `func() { releaseFermatSlice(fermats) }` (avec zéro allocation de closure si on retourne un drapeau ou slice poolé, ou bien un helper dédié sans allocation dans `transform` / `invTransform`), éliminant la pression sur `runtime.scanObject`.
     - Ajouter `(ba *BumpAllocator) AllocUnsafe(n int) []big.Word` (sans `clear(slice)`) pour `transform`, où les `len(p.A)` premiers coefficients ne nécessitent la mise à zéro que de `input[i][len(p.A[i]):]`.
- **Gain attendu** : Réduction des `allocs/op` de `FastDoubling/10M` de **~13 484 à < 250** ($-98\,\%$), suppression de `6,18 Mio` dans `IntTo` et `8,71 Mio` de repli `BumpAllocator` sur `MatrixExp/10M`, gain CPU de **$-8\,\%$ à $-15\,\%$** (suppression de `memclr`, `scanObject` et `mallocgc`).
- **Critères d'acceptation (`AC`)** :
  - `go build -gcflags="-m" ./internal/bigfft/` ne rapporte plus aucun échappement dans `executeReconstruction` ni dans `reconstructRange`.
  - Un test dédié vérifie 0 fallback dans `BumpAllocator` sur `fftmulTo` et `executeDoublingStepFFT` jusqu'à $N = 10^8$ et au-delà de $600 \ll 20$ bits.

### `REQ-PERF-05` [P1 — Haute] — Optimisation bas niveau de l'anneau de Fermat, de l'interface `arith_decl` et d'`invTransform`

- **Anomalies traitées** : `ANOM-09`, `ANOM-10`.
- **Spécification technique** :
  1. **Bindings assembleur directs et `//go:noescape`** ([`arith_decl.go`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/bigfft/arith_decl.go#L54-L83) & [`arith_purego.go`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/bigfft/arith_purego.go)) :
     - Ajouter `//go:noescape` sur toutes les déclarations `//go:linkname` d'`arith_decl.go`.
     - Lier directement `lshVU`, `rshVU` et `addMulVVWW` (présents sous `go:linkname` ou via `shlVU` / `addMulVVW` tout en vérifiant la présence des symboles `math/big` en Go 1.26+, avec équivalents miroir dans `arith_purego.go`).
  2. **Optimisation de `fermat.Shift` et `ShiftHalf`** ([`fermat.go`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/bigfft/fermat.go#L84-L157)) :
     - Dans `reconstructRange`, court-circuiter `i == 0` : `t1.ShiftHalf(dst2[0], 0, t2)` se réduit à `t1 := dst2[0]` (directement `dst2[0].Sub(dst1[0], dst2[0])`? Attention à l'aliasing `dst1[0]`/`dst2[0]` : utiliser `copy(t1, dst2[0])` puis `Sub`/`Add` — **zéro appel à `Shift`/`norm`/`shlVU`** !).
     - Dans `fermat.Shift(x, k)`, court-circuiter `kb == 0` (ne pas appeler `shlVU(z, z, 0)` qui effectue un `copy(z, z)` intégral inutile !), et si `k == 0` faire un simple `copy(z, x)` + `z.norm()`.
     - Fusionner la copie mot-à-mot et le décalage bit-à-bit `kb` lorsque possible (ou remplacer les boucles `for i := 0; i < kw; i++ { z[i] = 0 }` par `clear(...)`).
  3. **Division par $K = 2^k$ sur place et parallèle dans `(*PolValues).invTransform`** ([`fft_poly.go:346-355`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/bigfft/fft_poly.go#L346-L355)) :
     - Au lieu d'allouer un tampon `u` et d'exécuter séquentiellement `u.Shift(p[i], -int(k)); copy(p[i], u)` pour tous les $K$ résidus (`32,35 s` cum dans `default.pgo`), effectuer la division par $2^k$ **sur place** sur chaque résidu `x = p[i]` ($k < 64$ en pratique) :
       - Isoler les `k` bits de poids faible `rem = x[0] & ((1<<k) - 1)` ;
       - Exécuter `rshVU(x[:n], x[:n], k)` (plus propagation des bits de `x[n]` dans le mot de poids fort `x[n-1]`) ;
       - Comme $1 \equiv -2^{nW} \pmod{2^{nW}+1}$, soustraire `rem << (W - k)` à `x[n-1]` (ou ajouter son complément avec emprunt via `subVW`/`addVW`), puis `x.norm()`.
     - Paralléliser cette boucle de $K$ résidus via un découpage par tranches sur `getSemaphore()` lorsque $K \cdot (n+1) \ge \text{reconstructionMinParallelWords}$, en supprimant totalement le tampon `u` et le `copy`.
  4. **Élimination du `copy` dans `PolValues.mul` / `sqr` et optimisation de `basicSqr`** :
     - Dans `fermat.Mul` / `Sqr` (`fermat.go:188-276`), permettre de réduire directement dans `r.Values[i]` (capacité $2n+2$ dans le scratch et écriture finale directe dans `r.Values[i]` sans `copy(r.Values[i], z)`).
     - Dans `basicSqr` (`fermat.go:368-376`), accumuler la diagonale $x_i^2$ par `bits.Add` en une seule passe avec retenue propagée sur place au lieu de deux appels `addVW` par mot.
- **Gain attendu** : **$-15\,\%$ à $-25\,\%$** sur `fourierRecursiveUnified`, `invTransform` et le chemin FFT pur.
- **Critères d'acceptation (`AC`)** :
  - `go test -tags purego ./internal/bigfft/` et `go test ./internal/bigfft/` (avec `FuzzMul`, `FuzzSqr`, `TestFermat*`) passent à 100 %.
  - La politique de panique post-condition d'`ADR-0002` (`fermatPostConditionPanics`) reste strictement inchangée.

### `REQ-PERF-06` [P1 — Haute] — Refonte de performance du chemin matriciel (`MatrixFramework`, `matrix_ops.go` & `TransformCache`)

- **Anomalies traitées** : `ANOM-08`.
- **Spécification technique** :
  1. **Garde `ParallelFFTThreshold` dans [`MatrixFramework`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/fibonacci/matrix_framework.go#L72-L81)** :
     - Introduire `shouldParallelizeMatrix(opts, maxBit)` appliquant la même règle anti-contention que `FastDoubling` (`maxBit > opts.FFTThreshold` $\implies$ séquentiel sauf si `maxBit > ParallelFFTThreshold`), éliminant la contention de 4–7 FFT concurrentes entre `10M` et `50M`.
  2. **Zéro échappement dans [`matrix_ops.go`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/fibonacci/matrix_ops.go#L96-L280)** :
     - Remplacer les tranches `[]multiplicationTask` / `[]squaringTask` allouées dynamiquement avec adresses locales (`&p1`, `&a2`, `&ae`) par des tableaux fixes ou une écriture directe dans les champs du `matrixState` via des pointeurs pré-stockés (`&state.p1`…`&state.p7`), et conserver les signatures `executeTasks` / `executeMixedTasks` conformes à [`ADR-0008 R2`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/docs/adr/0008-audit-2026-06-rejected-candidates.md#L38-L48).
  3. **Exploitation des invariants algébriques des matrices de Fibonacci** :
     - Dans `multiplyMatrixStrassen` : si `s2.Sign() == 0` (toujours vrai pour les puissances de $Q$), **sauter la tâche `P1`** et poser `p1.SetInt64(0)` (**7 $\to$ 6 produits**, soit $-14{,}3\,\%$ de travail sur chaque pas Strassen !).
     - Dans `squareSymmetricMatrix` : lorsque la matrice est de type Fibonacci ($a - d = b$, vérifié en $O(1)$ ou par un flag `isFibMatrix` / test rapide si `mat.a.Cmp(...)` ou directement `b*(a+d) = a² - d²` après vérification $a - d = b$), déduire `bAd = a2 - d2` par une seule soustraction des carrés déjà calculés (**4 $\to$ 3 produits**, soit $-25\,\%$ sur chaque carré symétrique !), tout en conservant le repli général à 4 produits pour toute matrice symétrique arbitraire testée en unitaire.
  4. **Partage intra-opération des transformées FFT et optimisation de `TransformCache`** :
     - Dans `multiplyMatrixStrassen` et `multiplyMatrix2x2`, au-dessus du `FFTThreshold`, transformer les opérandes partagés (`m1.a`, `m1.d`, `m2.d`, etc.) **une seule fois localement** (à la manière d'`executeDoublingStepFFT`), réduisant le nombre de transformées de **21 à 11–13** sans contention sur le cache global.
     - Remplacer le hachage octet-par-octet FNV-1a (`writeUint64` à `4,69 s` dans `default.pgo`) par `hash/maphash` (opérant par mots de 64 bits via `maphash.Write` sur les octets bruts `unsafe.Slice` ou mots de `nat`, ~10–20× plus rapide), tout en gardant un verrou ou la sémantique de clé déterministe pour `TestComputeCacheKeyMatchesPolyKey`.
     - Ajouter un raccourci ou option évitant `putByKey` (copie `26,44 Mio`) lors d'un calcul unique sans réutilisation attendue (ou ne stocker que les opérandes réellement réapparaissant, tout en respectant l'invariance de `ADR-0010 R1` sur les redémarrages TUI et `bench`).
- **Gain attendu** : **$-35\,\%$ à $-60\,\%$** sur `MatrixExp` à $N \ge 10^6$ et réduction $> 50\,\%$ des allocations mémoire sur le chemin matriciel.
- **Critères d'acceptation (`AC`)** :
  - Tous les tests de `matrix_framework_test.go`, `fibonacci_strassen_test.go`, `fft_cache_test.go` et `calculator_equivalence_test.go` passent.

### `REQ-PERF-07` [P1 — Moyenne] — Parité de `FFTBasedCalculator` et pré-chauffage paresseux ciblé

- **Anomalies traitées** : `ANOM-05`, `ANOM-11`.
- **Spécification technique** :
  1. Doter [`FFTBasedCalculator`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/fibonacci/fft_based.go#L25) d'un slot `cachedState atomic.Pointer[CalculationState]` (et d'une logique `acquireStateForN` / `releaseStateWithResult` partagée avec `FastDoublingCalculator` sans duplication) et activer `useParallel = runtime.GOMAXPROCS(0) > 1 && normalizedOpts.ParallelThreshold > 0` afin que `shouldParallelizeMultiplicationCached` exploite le parallélisme au-delà de `ParallelFFTThreshold` (`5M` bits).
  2. Déplacer `bigfft.EnsurePoolsWarmed(n)` hors de `FibCalculator.CalculateWithObservers` vers l'entrée réelle des chemins `bigfft` (au premier franchissement de `FFTThreshold` dans `executeDoublingStepFFT` ou `smartMultiply`/`smartSquare`), afin que `GMPCalculator` et les calculs `FastDoubling` sous le seuil FFT (`N <= 1,4M`) paient **0 octet** de pré-chauffage `bigfft`.
  3. Corriger [`EstimateMemoryNeeds`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/bigfft/memory_est.go#L23-L85) pour qu'il calcule `k, m := GetFFTParams(2*wordLen + 2)` et `nWords := valueSize(k, m, 2)` :
     - `MaxWordSliceSize = (nWords + 1) * (1 << k)` ;
     - `MaxFermatSize = nWords + 1` (ex. `113` $\to$ classe `128` au lieu de `524 288` !) ;
     - `MaxNatSliceSize = MaxFermatSliceSize = 1 << k` (ex. `2 048` au lieu de `32 768` !) ;
     - Permettre le pré-chauffage incrémental si un calcul ultérieur dans le même processus demande un `n` plus grand que le premier.
- **Gain attendu** : Économie immédiate de **33 à 96 Mio** de RAM et **$-8,36\text{ Mio}$** sur `GMPCalculator/1M` ; rapprochement de `FFTBased/100M` vers `FastDoubling/100M` (**$-20\,\%$ à $-30\,\%$** sur `FFTBased/10M–100M`).
- **Critères d'acceptation (`AC`)** : `GMPCalculator/1M` alloue $< 300\text{ Kio}$ dès le 1er appel ; `FastDoubling/100K` alloue $< 150\text{ Kio}$ dès le 1er appel ; `mem-baseline` de `FastDoubling/10M` diminue nettement.

### `REQ-PERF-08` [P1 — Haute] — Mode `--details` en $O(1)$ sans conversion intégrale, déduplication `-o` et conversion décimale rapide (`FormatDecimalFast`)

- **Anomalies traitées** : `ANOM-06`.
- **Spécification technique** :
  1. **Calcul en $O(1)$ du nombre de chiffres et de la notation scientifique `%.6e` sans `result.String()`** :
     - Pour tout entier positif $x$ (dont $F(n)$), l'intervalle encadrant `x` est connu via ses seuls mots de poids fort (`bits := x.Bits()`, seuls les 2 à 4 mots supérieurs comptent pour les 7 premiers chiffres décimaux + le bit de garde).
     - En utilisant un pré-calcul exact $\log_{10}(x)$ via les mots supérieurs (ou un `big.Float` tronqué aux **128 bits de poids fort** seulement : `top := new(big.Int).Rsh(x, uint(bitLen - 128))` $\to$ coût constant **$< 5\text{ }\mu\text{s}$** et 16 octets au lieu de 20 secondes !), on obtient la mantisse et l'exposant décimal.
     - **Condition d'exactitude (absence d'ex-æquo ou frontière de décade)** : l'arrondi sur 7 chiffres à partir des 128 bits de poids fort est prouvé identique à `result.String()` sauf si les chiffres suivants forment un préfixe ambigu `...500000...` ou `...9999999500...` — ce qui, dans le cas particulier d'un calcul exact, ne survient jamais pour des puissances de 10 non triviales, et reste vérifiable en $O(1)$ par une borne d'erreur sur les bits tronqués ($\Delta < 2^{-100} \implies$ si l'intervalle ne contient pas de frontière $k + 0{,}5 \times 10^e$ ni $10^e$, l'arrondi est mathématiquement exact ; dans le seul cas rarissime d'incertitude, repli sûr sur la conversion complète).
     - Ainsi, `DisplayResult` n'appelle `result.String()` **que si `showValue == true`**.
  2. **Élimination des allocations dans `scientificNotation` et déduplication `-o`** :
     - Dans [`scientificNotation`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/cli/display.go#L159-L182), travailler sur un tableau sur pile `[7]byte` et une boucle sans allocation sur `digits[7:]`.
     - Dans [`analyzeResultsWithOutput`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/app/calculate.go#L202-L222), si `resultStr` a déjà été généré pour `DisplayResult` (`showValue == true`) et que `OutputFile != ""`, **transmettre `resultStr`** à `WriteResultToFile` au lieu de re-calculer `result.String()`.
     - Dans [`writeResult`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/cli/display.go#L383-L407) et `writeLastDigits`, utiliser `bufio.NewWriterSize(w, 256<<10)` (256 Kio au lieu de 4 Kio).
  3. **Conversion décimale diviser-pour-régner parallèle / FFT (`FormatDecimalFast`)** :
     - Pour les sorties nécessitant la chaîne décimale complète (`-c`, `-v`, `-q`, `-o`) au-delà d'un seuil (ex. $> 50 000$ mots $\approx 10^6$ chiffres), implémenter dans un helper dédié (`internal/bigfft` ou `internal/fibonacci`) une conversion diviser-pour-régner récursive exploitant `bigfft.Sqr` pour précalculer les puissances $10^{19 \cdot 2^k}$ et `QuoRem` (ou division rapide par inversion de Newton / Barrett via `bigfft.Mul`) sur les deux moitiés exécutées en parallèle jusqu'à un seuil feuille où `big.Int.Text(10)` (ou `strconv.FormatUint` sur base $10^{19}$) termine.
- **Gain attendu** :
  - `fibcalc -n 10000000 -algo fast -d` (sans `-c`) : **`1,73 s` $\to$ $< 0,18\text{ s}$** ($\times 10$).
  - `fibcalc -n 10000000 -algo fast -d -o` : **`3,00 s` $\to$ $< 1,70\text{ s}$** (et **$< 0,60\text{ s}$** avec `FormatDecimalFast`).
  - `fibcalc -n 100000000 -q` : **`22,1 s` $\to$ $< 4\text{–}6\text{ s}$**.
- **Critères d'acceptation (`AC`)** :
  - `TestScientificNotation_MatchesBigFloat` et les tests goldens CLI passent sur toute la plage.
  - Équivalence bit-à-bit vérifiée entre `FormatDecimalFast(x)` et `x.String()` jusqu'à $F(10^8)$.

### `REQ-PERF-09` [P2 — Moyenne] — Récursion FFT Schönhage–Strassen dans `fermat.Mul` / `fermat.Sqr` ($O(n \log n \log \log n)$)

- **Anomalies traitées** : Plafond asymptotique $\Theta(n^{\log_2 3})$ documenté dans `FFT.md` § *Complexity Analysis* lorsque $k$ sature à 16 (`N > 9,06·10^8`).
- **Spécification technique** :
  - Dans [`fermat.Mul`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/bigfft/fermat.go#L188-L214) et [`fermat.Sqr`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/bigfft/fermat.go#L253-L276), lorsque la taille du résidu `n` dépasse `getFFTThreshold()` (ex. $n > 1\,800$ mots), au lieu d'appeler `big.Int.Mul` suivi de `reduce(n)`, calculer directement le produit **modulo $2^{nW}+1$** via une transformée négacyclique récursive (en réutilisant/optimisant le schéma `NTransform` / `InvNTransform` existant dans `fft_poly.go` avec un `BumpAllocator` / pool, sans passer par la multiplication entière suivie d'un repli).
  - Prendre soin de choisir un sous-anneau compatible (`2^{n' W'}+1` où $k'$ divise $nW$) afin de respecter les conditions de divisibilité des racines primitives de l'unité, et limiter la profondeur parallèle au sémaphore existant `getSemaphore()` (avec acquisition non bloquante pour exclure tout interblocage).
- **Gain attendu** : Changement de classe de complexité de $\Theta(n^{1,585})$ à **$O(n \log n \log \log n)$** au-delà de $n_{\text{résidu}} > 1\,800$ mots (c'est-à-dire $F(n)$ pour $N > 10^9$).
- **Critères d'acceptation (`AC`)** :
  - `FuzzMul`, `FuzzSqr` et cross-validation contre `math/big` passent avec un `small/recursive` seuil abaissé en test unitaire pour couvrir le chemin récursif dès les tests rapides.
  - Les sentinelles de `fermatPostConditionPanics` (ADR-0002) restent respectées.

### `REQ-PERF-10` [P2 — Moyenne] — Recalibrage des seuils par défaut et fiabilisation statistique de `--calibrate`

- **Anomalies traitées** : `ANOM-07`, `ANOM-13`.
- **Spécification technique** :
  1. **Correction des heuristiques dans [`internal/config/thresholds.go`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/config/thresholds.go#L64-L142)** :
     - Aligner `parallelThresholdFromCPUCount` et `estimateParallelThresholdForHeuristic` sur les mesures de `docs/CALIBRATION.md` :
       - `numCPU == 1` $\to$ `0` (séquentiel) ;
       - `numCPU <= 4` $\to$ `16 384` bits ;
       - `numCPU <= 16` $\to$ `16 384` bits ;
       - `numCPU > 16` $\to$ `24 576` ou `32 768` bits (plus de pénalité 15× à `512` bits !).
     - Aligner `estimateStrassenThresholdForHeuristic` sur le vrai croisement mesuré (~`1 024` bits) : retourner `1 024` bits dès `numCPU >= 4` (au lieu de `224`–`256` bits qui sont 1,65× plus lents) et `2 048` bits sinon.
     - Réévaluer `DefaultFFTThreshold` (`constants.go`) et `estimateFFTThresholdForHeuristic` via campagne A/B `benchstat` : tester l'abaissement de `460K–500K` vers **`180K–260K` bits** (proche de `bigfft.defaultFFTThresholdWords = 115 200` bits), où `executeDoublingStepFFT` (5 transformées pour 3 produits) devrait battre Karatsuba dès $N \approx 6 \cdot 10^5$–$10^6$.
     - Incrémenter `CurrentProfileVersion` (4 $\to$ 5) si le format ou l'interprétation change pour invalider les anciens profils biaisés.
  2. **Fiabilisation de `--calibrate` et `adaptive.go`** :
     - Dans [`runPassSequence`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/calibration/calibration.go#L181-L242) : effectuer un tir de chauffe avant la boucle de mesure (pour stabiliser les pools, caches et fréquence CPU), exécuter au moins **3 essais entrelacés ou médians par candidat** avec `NullProgressReporter` pendant la fenêtre chronométrée (pas d'I/O terminal concurrente faussant le temps de calcul), et étendre la grille `parallelThresholdsFor` jusqu'à `65 536` bits.
     - Élargir `GenerateQuickStrassenThresholds` à `{768, 1024, 1536, 2048, 3072, 4096}`.
     - Dans `persistCalibrationProfile`, ne pas inscrire `Confidence = 1.0` pour `OptimalFFTThreshold` et `OptimalStrassenThreshold` s'ils proviennent d'une heuristique statique sans mesure, ou déléguer à `CompleteStrategy` qui mesure effectivement les trois dimensions.
- **Critères d'acceptation (`AC`)** : Tous les tests de `internal/config/thresholds_test.go`, `internal/calibration/*_test.go` mis à jour et validés ; gain mesuré sur `FastDoubling/1M` via `benchstat`.

### `REQ-PERF-11` [P2 — Basse/Moyenne] — Optimisations de `calculateSmall`, `FastDoublingMod`, `GMPCalculator` et `metrics.Compute`

- **Anomalies traitées** : `ANOM-12`, `ANOM-14`.
- **Spécification technique** :
  1. **`calculateSmall(n)` et `Calculate` sans observeur** (`internal/fibonacci/calculator.go`) :
     - Remplacer la boucle `*big.Int` pour $n \le 93$ par deux registres `uint64` (`a, b = b, a+b`) et un seul `new(big.Int).SetUint64(b)` (**0 allocation intermédiaire**). *(Attention au commentaire P2-04 : garder la cohérence fonctionnelle avec `cmd/generate-golden/main.go#fibBig`).*
     - Dans `FibCalculator.Calculate(...)`, si `progressChan == nil`, appeler directement `c.CalculateWithObservers(ctx, nil, calcIndex, n, opts)` sans allouer `NewProgressSubject()`.
  2. **`FastDoublingMod` (`internal/fibonacci/modular.go`)** :
     - Voie rapide pure `uint64` (via `bits.Mul64` / `bits.Add64` modulo `10^K`) lorsque $K \le 18$ (et/ou période de Pisano modulo $10^K$ combinée à $2^K$ et $5^K$ si souhaité, ou doublement modulaire `uint64` en 0 allocation !).
     - Dans la boucle `big.Int` pour grand $K$ : remplacer `t1.Lsh(fk1, 1); t1.Sub(t1, fk); t1.Mod(t1, m)` par une soustraction/addition conditionnelle en $O(\log m)$ (`if t1.Sign() < 0 { t1.Add(t1, m) } else if t1.Cmp(m) >= 0 { t1.Sub(t1, m) }`), idem pour `t1.Add(fk, fk1)` (jamais de division euclidienne `Mod` sur une addition !), et permuter les pointeurs (`fk, fk1, t1 = t1, t2, fk`) au lieu de `fk.Set(t1)`.
     - Pour $K > 50\,000$ chiffres, utiliser une réduction de Barrett basée sur `bigfft.MulTo` pour $O(M(K) \log n)$ au lieu de la division `math/big` $O(K^2)$.
  3. **`GMPCalculator` (`internal/fibonacci/calculator_gmp.go`)** :
     - Permuter les pointeurs `*gmp.Int` (`a, b, t1, t2`) au lieu de `a.Set(t1); b.Set(t2)`.
     - Convertir le résultat final sans allouer une chaîne d'octets big-endian intermédiaire (`g.Bytes()`) en copiant directement les limbs ou via `SetBits` si compatible, et évaluer l'exposition directe d'un appel `C.mpz_fib_ui` lorsque $n$ tient dans `unsigned long` (ou garder les deux sous benchstat pour documentation comparative dans `GMP.md`).
  4. **`metrics.Compute` (`internal/metrics/indicators.go`)** :
     - Calculer `digitalRoot(x)` sans allouer ni copier `x` : sommer les mots `x.Bits()` modulo 9 (puisque $2^{64} \equiv 4 \pmod 9$ et $2^{32} \equiv 4 \pmod 9$ !), avec une passe linéaire sans division multi-mots : $O(\text{len}(x))$ sans allocation.
     - Calculer `lastNDigits(x, 20)` sans division complète `Mod(x, 10^20)` ni `x.Cmp(mod)` : calculer `x mod 5^20` (via réduction mot à mot dans `uint64` car $5^{20} = 95\,367\,431\,640\,625 < 2^{47}$, donc $2^{64} \bmod 5^{20}$ tient dans un `uint64` et chaque mot s'accumule par `bits.Mul64`/`bits.Div64` en **0 allocation** !), puis combiner par le théorème des restes chinois avec `x.Bits()[0] & ((1<<20)-1)` ($x \bmod 2^{20}$).
- **Critères d'acceptation (`AC`)** : 0 allocation dans `digitalRoot`, `lastNDigits` et `FastDoublingMod` ($K \le 18$) ; tests de propriété et `FuzzFastDoublingMod` verts.

### `REQ-PERF-12` [P3 — Finale] — Régénération du profil PGO et durcissement du protocole de baseline

- **Anomalies traitées** : `ANOM-14` (volet PGO), dispersion mesurée à `-benchtime=1x` (`± 46 %` dans `bench-scale-2026-09.txt` et note du `Makefile` L245-249).
- **Spécification technique** :
  1. Une fois les jalons 1 à 3 fusionnés, régénérer [`cmd/fibcalc/default.pgo`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/cmd/fibcalc/default.pgo) via `make pgo-profile` (avec un profil combinant également le chemin de conversion décimale `format`/`cli` si souhaité, ou via le Makefile existant).
  2. Mettre à jour `make bench-baseline` et `docs/audits/bench-baseline.txt` en passant de `-benchtime=1x` à `-benchtime=3x -count=8` (après un tour de chauffe, comme recommandé dans le commentaire du [`Makefile`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/Makefile#L245-L249)), afin que les écarts $\le 5\,\%$ ne soient plus noyés dans le bruit du premier échantillon à froid.
- **Critères d'acceptation (`AC`)** : Nouvelle baseline archivée dans `docs/audits/` et profil `default.pgo` validé par comparaison PGO vs no-PGO via `benchstat`.

---

## 5. Contraintes Architecturales, Conformité aux ADR et Matrice des Risques

### 5.1 Respect impératif des décisions d'architecture (ADR)

Toute implémentation issue de ce PRD doit respecter sans exception les décisions fermées suivantes :

| Référence ADR | Invariant contraignant l'implémentation |
|---|---|
| [`ADR-0002`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/docs/adr/0002-recover-strategy.md) | `bigfft.{Mul,MulTo,Sqr,SqrTo}` doivent continuer à re-propager les trois sentinelles de `fermatPostConditionPanics` ; les wrappers `*Safe` de `fermat.go` restent conservés comme documentation exécutable testée. |
| [`ADR-0005`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/docs/adr/0005-gc-control-concurrent.md) | Le refcount `gcGlobalMu` / `gcActiveDepth` de `GCController` reste process-wide et panic-safe (`WithGC`). |
| [`ADR-0008`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/docs/adr/0008-audit-2026-06-rejected-candidates.md) | Conserver les seams `executeTasks`, `executeMixedTasks`, `ColorProvider`, `MockCalculator`, `GetFFTParams`, `PolyFromInt`, `ValueSize`. |
| [`ADR-0009 R3`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/docs/adr/0009-audit-2026-07-cleanup-and-rejected-fib05.md#L42-L56) & [`R4`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/docs/adr/0009-audit-2026-07-cleanup-and-rejected-fib05.md#L58-L175) | Conserver le cluster d'oracles `bigfft` (`Poly.{Mul,Transform,NTransform}`, `PolValues.{InvNTransform,Clone}`, `AddVV`, `SubVV`, `AddMulVVW`). Tout ajustement du facteur d'arène exige le protocole complet `benchstat` A/B double ordre archivé dans `docs/audits/`. (`REQ-PERF-04` garde `×10` intact.) |
| [`ADR-0010 R1/R2`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/docs/adr/0010-audit-2026-09-decisions.md#L106-L152) | Conserver `AllocBigInt`/`UsedWords` et les autres oracles. Ne pas réduire `FFTCacheMaxBytesFactor` à `4×` sans remplacer la sémantique de cache. |
| [`ADR-0013 D1`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/docs/adr/0013-evaluation-2026-09-decisions.md#L28) | Ne pas réintroduire de gestionnaire dynamique de seuils dans la boucle de doublement. |
| [`ADR-0014 D2/D4`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/docs/adr/0014-suivi-2026-10-decisions.md#L40-L43) | Toute modification de `arith_decl.go` (`go:linkname`) doit être répliquée à l'identique dans `arith_purego.go` (`-tags purego`). La liste blanche de 47 arêtes dans [`internal/arch_test.go`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/arch_test.go) ne doit pas être violée ni contournée (ex. `internal/bigfft` n'importe jamais aucun paquet interne). |
| [`audit_ids_test.go`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/internal/audit_ids_test.go) | **Point d'attention critique** : `TestAuditIdentifiersResolve` fait échouer `go test ./...` si un commentaire de fichier `.go` cite un identifiant de forme `PREFIX-NN` (comme `ANOM-01` ou `REQ-01`) non listé dans [`docs/audits/INDEX.md`](file:///home/antigravity/agbruneau/Fibonacci/FibGo/docs/audits/INDEX.md). Lors de l'implémentation, **soit** enregistrer les nouveaux préfixes dans `INDEX.md`, **soit** rédiger les commentaires Go en prose sans code abrégé. |

### 5.2 Matrice des risques et parades

| Risque | Probabilité | Sévérité | Parade / Vérification obligatoire |
|---|---|---|---|
| **Aliasing mémoire dans `CalculationArena` / `invTransform` sur place** | Moyenne | Critique | Conserver le deep-copy final dans `ReleaseStateWithResult` (`fastdoubling.go`) ; tester systématiquement la réutilisation sur 2 appels consécutifs avec `GOEXPERIMENT` / `-race` et `TestStateBump_PinnedAcrossCachedCalls`. |
| **Erreur d'arrondi décimal dans `--details` en $O(1)$ (`REQ-PERF-08`)** | Faible | Moyenne | Calculer explicitement la marge d'incertitude sur les 128 bits supérieurs ; basculer sur la conversion exacte si l'intervalle chevauche un seuil de demi-paire ou une puissance de 10 ; valider contre `big.Float` sur des milliers de valeurs aléatoires et frontières. |
| **Débordement entier 32 bits (`GOARCH=386`, `arm`)** | Moyenne | Haute | Utiliser `bits.UintSize`, vérifier les multiplications `EstimateBumpCapacity` et `arenaTotalWords` sans `int` overflow ; valider systématiquement avec `GOOS=linux GOARCH=386 go test ./...`. |
| **Régression `purego` ou `-tags gmp`** | Faible | Haute | Toute modification d'`arith_decl.go` ou des calculateurs doit passer `go test -tags purego ./internal/bigfft/` et `go test -tags gmp -race ./internal/fibonacci/`. |
| **Contention sous-estimation/sur-abonnement avec récursion FFT (`REQ-PERF-09`)** | Moyenne | Moyenne | Utiliser exclusivement une acquisition non bloquante (`select { case sem <- struct{}{}: ... default: ... }`) sur `getSemaphore()` pour éviter tout deadlock entre niveaux récursifs. |
| **Dérive thermique ou biais d'ordre dans les mesures de seuils** | Élevée | Moyenne | Mesures séquentielles exclusives en protocole A/B entrelacé double ordre (ABBA), avec `-count=8` minimum et verdict `benchstat` ($p < 0{,}01$, pas de régression $> 5\,\%$). |

---

## 6. Feuille de Route d'Implémentation & Critères de Validation Finale

### 6.1 Découpage en 4 jalons incrémentaux

| Jalon | Lot d'exigences | Ratio Gain / Risque | Objectif mesurable du jalon |
|---|---|---|---|
| **Jalon 1 — Assainissement Mémoire & GC** | `REQ-PERF-03`, `REQ-PERF-04`, `REQ-PERF-07` | **Très élevé / Faible** | `gc_cycles = 0` sous `--algo all`, `-98 %` d'`allocs/op` sur `FastDoubling/10M`, 0 fallback tas `BumpAllocator`/`IntTo`, économie 33–96 Mio de pré-chauffage, parité `FFTBased`. |
| **Jalon 2 — Percées du Noyau Arithmétique** | `REQ-PERF-01`, `REQ-PERF-02`, `REQ-PERF-05` | **Très élevé / Moyen** | Dernière étape `1M`/`2S`, évaluation A/B deux carrés de Takahashi, `//go:noescape` + noyaux directs, `invTransform` parallèle sur place, `Shift` sans copie redondante. |
| **Jalon 3 — Chemin Matriciel, Décimal & Modes Spécialisés** | `REQ-PERF-06`, `REQ-PERF-08`, `REQ-PERF-11` | **Élevé / Moyen** | `MatrixExp` $-35\,\%$ à $-60\,\%$, `--details` sans `-c` en $< 0,18\text{ s}$ à $10^7$, `FormatDecimalFast` $\times 3$–$\times 6$, `FastDoublingMod` / `GMPCalculator` / `metrics` optimisés. |
| **Jalon 4 — Seuils, Calibration, Récursion FFT & PGO** | `REQ-PERF-09`, `REQ-PERF-10`, `REQ-PERF-12` | **Moyen à élevé / Moyen-Élevé** | Récursion $O(n \log n \log \log n)$ dans `fermat.Mul`/`Sqr`, seuils et `--calibrate` fiabilisés, `default.pgo` et `bench-baseline.txt` régénérés. |

### 6.2 Gate de validation obligatoire à chaque jalon

Chaque jalon livré devra valider sans exception l'ensemble de la batterie ci-dessous depuis `/home/antigravity/agbruneau/Fibonacci/FibGo` :

```bash
# 1. Gate complet (build, vet, test -race -shuffle=on, gmp, golangci-lint, couverture >= 90%, govulncheck)
bash scripts/check.sh

# 2. Validation des variantes de compilation (purego, 32 bits, gmp explicite)
go test -tags purego ./internal/bigfft/
GOOS=linux GOARCH=386 go test ./...
go test -tags gmp -race -shuffle=on ./internal/fibonacci/

# 3. Vérification de non-échappement sur les chemins chauds
go build -gcflags="-m" ./internal/bigfft/ ./internal/fibonacci/ 2>&1 | grep -E "executeReconstruction|reconstructRange|ExecuteDoublingLoop|matrix_ops"

# 4. Non-régression et validation de gain statistique (ABBA double ordre)
go test -bench='BenchmarkFibonacci/(FastDoubling|MatrixExp|FFTBased)' \
    -benchmem -run='^$' -count=8 -benchtime=3x ./internal/fibonacci/ > /tmp/after.txt
benchstat docs/audits/bench-baseline.txt /tmp/after.txt
```

# Audit exhaustif, mise à l'échelle F(10B) et banc comparatif FibCPU vs FibGPU (2026-12-08)

- **Date** : 2026-12-08
- **Portée** : `FibCPU/` exclusivement (`0` fichier modifié dans `FibGPU/` et `FibPolyglotte/`)
- **Commits** : base `a3e9b132fd2f4ddbd400fe9350006b8208b3cb8b` (`a3e9b13`) → arbre code + PGO certifié `5b93e9af1e2db1edf14ca214b73a6b7a719dbe13` (`5b93e9a`)
- **Décisions d'architecture** : [ADR-0016](../adr/0016-audit-2026-12-08-scale-10b-decisions.md)
- **Méthode** : campagne multi-agents à périmètres disjoints (`bigfft-core`, `fib-engine`, `app-cli-runtime`, `shepherd`) avec révision contradictoire et certification indépendantes (`verifier`, séparation *Builder != Grader*).

---

## 1. Environnement matériel et logiciel

| Composant | Configuration mesurée |
|---|---|
| **CPU** | Intel Core Ultra 9 275HX — 24 threads hybrides (8 P-cores Lion Cove + 16 E-cores Skymont) |
| **Mémoire vive** | 63,38 GiB RAM hôte |
| **GPU local** | NVIDIA GeForce RTX 5080 Laptop GPU (16 GiB VRAM ; `15,78 Go` libre mesuré) |
| **Systèmes** | Windows 11 natif (`windows/amd64`) + WSL2 Ubuntu 24.04 (`linux/amd64`) |
| **Chaîne Go** | `go1.27.4` (auto-détectée en WSL2 non-interactif par `scripts/check.sh --print-go` sans `PATH` manuel) |
| **Outils épinglés** | `golangci-lint v2.15.0`, `govulncheck v1.7.0`, `benchstat` (`/home/agbruneau/go/bin/benchstat`), `libgmp` système en WSL2 |
| **Contrainte `FibGPU`** | Exécution strictement locale (`--target local`, **`0 CU` Google Colab**) |
| **Contrainte mémoire `FibCPU`** | **Aucun `GOMEMLIMIT` manuel** sur toute la plage `1M..10B` |
| **Métriques de code (`make stats`)** | 22 paquets Go (19 sous `internal/`, 2 sous `cmd/`), **24 804 LOC** de production, **38 682 LOC** de tests, **47 arêtes exactes** (`internal/arch_test.go`) |

---

## 2. Inventaire complet des 112 constats implémentés

La campagne couvre **112 constats** vérifiés et clos : **98 constats d'audit initial** (`30` `bigfft` + `25` `fib-engine` + `43` `app-cli-runtime`) plus **14 constats de révision contradictoire et de certification** (`REV-01` à `REV-14`).

### 2.1 Noyau `internal/bigfft` — 30 constats (`PERF-BIGFFT-01..14`, `ANOM-BIGFFT-01..16`)

#### Performance (`PERF-BIGFFT-01` .. `PERF-BIGFFT-14`)

| ID | Sévérité | Fichiers | Résolution implémentée |
|---|---|---|---|
| `PERF-BIGFFT-01` | Critique | `internal/bigfft/fft_recursion.go` | `maxParallelFFTDepth` dynamique `max(3, ceil(log2(GOMAXPROCS)))` (= `5` sur 24 threads, jusqu'à 32 branches bornées par sémaphore) avec garde `minDeepParallelWords = 4096` pour `depth >= 3`. |
| `PERF-BIGFFT-02` | Haute | `internal/bigfft/fft_poly.go`, `fft_recursion.go` | Work-stealing atomique lock-free (`parallelSteal`) sur `executeReconstruction`, `normalizeInvTransform`, `twistWithBump`, `untwistWithBump`, `prepareTransformInput`, `intToParallel` et `runPointwise*`, équilibrant P-cores et E-cores. |
| `PERF-BIGFFT-03` | Haute | `internal/bigfft/fft.go`, `fermat.go` | Relèvement `fftSizeThreshold[15]` `600<<20 -> 900<<20` (`F(1B)` reste à `k=15`, −25 % RAM / −30 % papillons) et calibration empirique `defaultFermatRecursiveFFTThreshold = 1152` (2,06×–3,83× plus rapide à `n=1792..3328` que Karatsuba). |
| `PERF-BIGFFT-04` | Critique | `internal/bigfft/pool.go`, `bump.go`, `pool_warming.go`, `fft_poly.go`, `fft_cache.go` | Pools `natSlicePools`/`fermatSlicePools`/`bumpFermatSlicePools` étendus jusqu'à `262 144` (`k=18`) ; recycleur 64 bits `largeWordPools` (20 classes quart d'octave `20M..512M` mots, `New: nil`, non préchauffé) + `ReserveLargeWordCap` ; `Release()` précoce avant `invTransform`. |
| `PERF-BIGFFT-05` | Haute | `internal/bigfft/pool.go`, `allocator.go`, `fft_recursion.go`, `fft_poly.go` | Pools de pointeurs (`*[]big.Word`, `*fermat`, `*[]nat`, `*[]fermat`, 0 boxing SA6002), remplacement de `panicCh` par `var rAsync any`, suppression des fermetures échappantes dans `runPointwiseMulSlices`/`SqrSlices`. |
| `PERF-BIGFFT-06` | Haute | `internal/bigfft/bump.go`, `fft_poly.go` | Marques scopées `ba.save()`/`ba.restore()` et découpage 3 indices (`[lo:hi:hi]`) éliminant les faux positifs `math/big.alias()` ; `EstimateBumpCapacity` réduit ~2× ; nouvelle API `EstimateTransformBumpCapacity`. |
| `PERF-BIGFFT-07` | Critique | `internal/bigfft/fermat.go`, `fft_poly.go`, `fft_recursion.go` | `fermatNegacyclicMulInBump`/`SqrInBump` 100 % sur `BumpAllocator` réutilisable par worker (`0 alloc/op`), `fourierSequential` sans sonde sémaphore + garde atomique `semInUse`, `addVWInPlace`/`subVWInPlace`, `twistChunkIntoFermat`/`untwistFermatsDirect` sans copie intermédiaire. |
| `PERF-BIGFFT-08` | Haute | `internal/bigfft/fft_poly.go` | Scratch `runPointwise*` ramené de `8*n+1` à `2*n+2` (ou `0` sur chemin récursif bump worker) alloué hors boucle ; suppression de la copie du dernier bloc partiel dans `polyFromNat` ; nouvelle API `PolyFromIntPooled`. |
| `PERF-BIGFFT-09` | Haute | `internal/bigfft/fermat.go`, `fft_recursion.go` | `Shift` fast-path `kw == 0 && !neg && x[n] == 0`, cas de base `fourierBase2` (radix-4 `size == 2`), spécialisation `omega2shift` pair, généralisation `addVWInPlace`/`subVWInPlace`. |
| `PERF-BIGFFT-10` | Haute | `internal/bigfft/fft_poly.go` | Parallélisation du remplissage `prepareTransformInput` (`copy`+`clear`) et d'`IntTo` en 2 phases (accumulation disjointe + raccord $O(W\cdot n)$) avec tronquage des zéros de queue. |
| `PERF-BIGFFT-11` | Moyenne | `internal/bigfft/fermat.go` | Déroulage 4× de `shrVU` et tronquage des zéros de queue dans `basicMul`/`basicSqr`. |
| `PERF-BIGFFT-12` | Moyenne | `internal/bigfft/decimal.go` | `FormatDecimalFast` (`buildDecimalPowers`, `computeReciprocal`, `quoRemFast`) routé vers `mulToUncached`/`sqrToUncached` (0 pollution `TransformCache`) + `decimalLeafBufPool` dans `renderDecimalLeaf`. |
| `PERF-BIGFFT-13` | Moyenne | `internal/bigfft/arith_purego.go` | Indices BCE sur les 6 primitives arithmétiques + sortie anticipée `c == 0` dans `addVW`/`subVW` (élimine $O(n^{3/2})$ sous `-tags purego`). |
| `PERF-BIGFFT-14` | Moyenne | `internal/bigfft/fft_cache.go` | Pré-vérification sous `RLock` et allocation/copie hors `tc.mu.Lock()` dans `putByKey` (fin de la contention lecteurs/écrivains). |

#### Anomalies (`ANOM-BIGFFT-01` .. `ANOM-BIGFFT-16`)

| ID | Sévérité | Fichiers | Résolution implémentée |
|---|---|---|---|
| `ANOM-BIGFFT-01` | Critique | `internal/bigfft/decimal.go`, `decimal_test.go` | `sciFloat{mant big.Float, exp int64}` normalisé `[0.5, 1)` + table 61 bits `pow10Pow2Lo/Hi` à arrondi dirigé (`formatScientific128Top`) : supprime la limite `big.MaxExp` et l'OOM 31,2 Gio sur `F(10B) -d` (`O(1)`, 0 alloc). |
| `ANOM-BIGFFT-02` | Majeure | `internal/bigfft/fft_cache.go` | Remise à zéro de `cache.currBytes = 0` sur désactivation (`!config.Enabled`) dans `SetTransformCacheConfig`. |
| `ANOM-BIGFFT-03` | Haute | `internal/bigfft/pool.go` | `clear(s)` avant `Put` dans `releaseNatSlice*`/`releaseFermatSlice*` (supprime le pinning GC multi-Gio ; complété sur sous-slices par `REV-04`). |
| `ANOM-BIGFFT-04` | Haute | `internal/bigfft/bump.go` | `bumpAllocatorPools` classé en 4 paliers (`4K/64K/1M/16M` mots) ; `ReleaseBumpAllocator` plafonne la rétention à `<= 16M` mots et recycle les tampons `> 16M` mots vers `largeWordPools` (`ba.buffer = nil`). |
| `ANOM-BIGFFT-05` | Haute | `internal/bigfft/fermat.go` | Garde `len(z) != len(y)` dans `Add` et `Sub` (prévient une lecture hors-limites en assembleur `addVV`/`subVV`). |
| `ANOM-BIGFFT-06` | Moyenne-Haute | `internal/bigfft/fft_poly.go`, `fft.go` | `IntTo` calcule `maxEnd` exact sur tous les coefficients (polynômes irréguliers) ; `valueSize` garde `k < extra` et calcule `n` en `int64`. |
| `ANOM-BIGFFT-07` | Moyenne | `internal/bigfft/fft_cache.go` | Éviction du surplus sur réduction de `MaxEntries`/`MaxBytes`, rejet de `MaxEntries <= 0` et calculs `int64` sans overflow 32 bits. |
| `ANOM-BIGFFT-08` | Moyenne | `internal/bigfft/fft_recursion.go`, `fft_poly.go`, `decimal.go` | `concurrencySemaphore` initialisé en `init()` à `GOMAXPROCS(0)` + `maxFFTWorkers()` respectant cgroups/`-cpu=1`. |
| `ANOM-BIGFFT-09` | Moyenne | `internal/bigfft/fermat.go`, `arith_purego.go` | Masquage `s &= bits.UintSize - 1` appliqué avant `if s == 0` dans `shrVU` et `shlVU`. |
| `ANOM-BIGFFT-10` | Moyenne | `internal/bigfft/fft_poly.go` | Garde `m <= 0` dans `polyFromNat` et conservation de la dernière tranche partielle sans copie (domaine séparé ensuite dans `REV-14`). |
| `ANOM-BIGFFT-11` | Moyenne | `internal/bigfft/fft_cache_test.go` | Retrait de `t.Parallel()` dans `TestSetTransformCacheConfig` et restauration de la config globale via `t.Cleanup`. |
| `ANOM-BIGFFT-12` | Mineure | `internal/bigfft/bump.go`, `decimal.go`, `fermat.go` | Garde `n <= 0` dans `Alloc`/`AllocUnsafe`, calculs `int64` dans `formatDecimalDC`/`Shift` et précondition d'aliasing documentée sur `Shift`. |
| `ANOM-BIGFFT-13` | Mineure | `internal/bigfft/fft.go` | Déduplication `getFFTParams64` pour `GetFFTParams`/`fftSize`/`fftSizeSqr` et garde `words <= 0`. |
| `ANOM-BIGFFT-14` | Mineure | `internal/bigfft/fft.go`, `fft_core.go` | Retour d'erreur explicite sur opérande `nil` dans `Mul`/`MulTo`/`Sqr`/`SqrTo`, `defer rp.Release()`, retrait de `rp.M = m` redondant. |
| `ANOM-BIGFFT-15` | Mineure | `internal/bigfft/doc.go`, `fft_cache.go`, `fft_poly.go` | `doc.go` corrigé (`hash/maphash`), `Clear()` remet `tc.accesses = 0`, `getByKey` vérifie `cur == elem`, `InvNTransform` poolé. |
| `ANOM-BIGFFT-16` | Mineure | `internal/bigfft/*_test.go` | Hausse des tailles des tests FFT dédiés au-dessus de `1800` mots, assertions corrigées et `defer Release()` ajoutés. |

### 2.2 Moteur `internal/fibonacci` — 25 constats (`PERF-FIB-01..11`, `ANOM-FIB-01..14`)

#### Performance (`PERF-FIB-01` .. `PERF-FIB-11`)

| ID | Sévérité | Fichiers | Résolution implémentée |
|---|---|---|---|
| `PERF-FIB-01` | Critique | `internal/fibonacci/fastdoubling.go`, `fft.go` | Dimensionnement `fftBumpCapWords` via `bigfft.EstimateTransformBumpCapacity(wordsNeeded + FFTSafetyMarginWords)` (au lieu de `EstimateBumpCapacity(2*wordsNeeded)`), `ba.Reset()` entre transforms séquentiels et réutilisation de `ba` dans `MulWithBump`/`SqrWithBump`/`InvTransformWithBump` (`s.bump` `10B` réduit ~6,5 Gio → ~1,75 Gio). |
| `PERF-FIB-02` | Critique | `internal/fibonacci/memory/arena.go`, `fastdoubling.go`, `doubling_framework.go`, `fft.go` | Arène `CalculationArena` ramenée de `10×` à **`~2,66×`** (`5 × (w/2 + w/32 + 512)`, ~−6 Gio à `10B`) ; résultat final (`i == 0`) alloué hors arène et transféré sans copie via `s.detachedResult` ; `ReserveLargeWordCap` scopé dans `ExecuteDoublingLoop`/`ExecuteMatrixLoop`. |
| `PERF-FIB-03` | Haute | `internal/fibonacci/memory/budget.go`, `gc_control.go`, `options.go` | Plafonnement `FFTCacheMaxBytesCap = 512 MiB` ; recalibration `EstimateMemoryUsage` (`state=6×`, `fft=10×`, `cache=min(48×, 512 MiB)`, `overhead=2×+min(114×, 768 MiB)+10 MiB` → **`15,8 GiB`** à `10B` vs `145,5 GiB`) permettant **`gc_cycles = 0`** sur `1M..10B` sans `GOMEMLIMIT` manuel. |
| `PERF-FIB-04` | Haute | `internal/fibonacci/fft.go`, `doubling_framework.go`, `matrix_ops.go` | Propagation `inParallel` dans `executeTakahashiFinalStep*`/`executeFFTProductInto`, `transformPairWithBump` parallèle sur worker bump + `Release()` précoce avant `InvTransform` + `PolyFromIntPooled` sur tous les sites FFT. |
| `PERF-FIB-05` | Haute | `internal/fibonacci/constants.go`, `fastdoubling.go`, `matrix_framework.go` | Alignement `DefaultParallelThreshold = 16384`, `DefaultStrassenThreshold = 1024`, et fenêtre outer-parallel calibrée empiriquement `(ParallelFFTThreshold = 1_000_000, ParallelFFTMaxBits = 4_000_000]` bits (`10M` profite du recouvrement L3 ; `100M..10B` laisse `bigfft` 24 cœurs sans duplication de tampons). |
| `PERF-FIB-06` | Haute | `internal/fibonacci/matrix_ops.go`, `matrix_framework.go` | Produit symétrique Fibonacci **3 produits** (`isFibSymMatrix`), carré `Q^(2^i)` **2 carrés** (`knownFibDet`), chemin FFT local + `EstimateTransformBumpCapacity` + `SqrWithBump` dans `multiplyFinalMatrixEntry` et `fftSqrMatrixElement`. |
| `PERF-FIB-07` | Moyenne | `internal/fibonacci/doubling_framework.go`, `fft.go` | `addTwoInPlace`/`subTwoInPlace` $O(1)$ amorti et `takahashiCombineOdd`/`Even` fusionné en 1 passe sur `[]big.Word` (sans toucher `T3`). |
| `PERF-FIB-08` | Moyenne | `internal/fibonacci/modular.go` | `addMod64`/`subMod64` carry-safe sur tout `uint64` (`--last-digits 19` 0 alloc) et récurrence Takahashi 2 carrés sur les 3 paliers (`uint64`, `big.Int`, Barrett). |
| `PERF-FIB-09` | Moyenne | `internal/fibonacci/common.go`, `doubling_framework.go` | Exécution inline du dernier opérande dans `executeParallel2`/`executeParallel3` avec garde `recover` + `wg.Wait()` avant re-panic. |
| `PERF-FIB-10` | Moyenne | `internal/fibonacci/calculator_gmp.go` | Carrés Takahashi parallèles (`executeParallel2`) dans `gmpTakahashiState` et `Clear()` des 4 tampons morts avant `Bytes()` / `res.Clear()` avant `SetBytes()`. |
| `PERF-FIB-11` | Moyenne | `internal/fibonacci/fft.go` | Pré-chauffage `ensureStateFFTPoolsWarmed` unique par calcul (`s.fftWarmed`) dimensionné à `s.targetN/2 + 2`. |

#### Anomalies (`ANOM-FIB-01` .. `ANOM-FIB-14`)

| ID | Sévérité | Fichiers | Résolution implémentée |
|---|---|---|---|
| `ANOM-FIB-01` | Haute | `internal/fibonacci/memory/arena.go`, `fastdoubling.go` | Unification `ArenaSizingForN` sur `bits.UintSize` (corrige le sous-dimensionnement 2× en 32 bits). |
| `ANOM-FIB-02` | Haute | `internal/fibonacci/memory/gc_control.go` | Hausse monotone de `GOMEMLIMIT` (`gcAppliedLimit`), idempotence par instance (`begun atomic.Bool`) et conservation de `gcAggressivePending` en exécution concurrente. |
| `ANOM-FIB-03` | Moyenne | `internal/fibonacci/options.go`, `constants.go` | Plafonnement préalable à `FFTCacheMaxBytesCap = 512 MiB` sans débordement `uint64` / `int32`. |
| `ANOM-FIB-04` | Moyenne | `internal/fibonacci/matrix_types.go`, `fastdoubling.go` | Garde anti-bloat sur `fftBump` et `cap(z.Bits())` dans `matrixStateOversized`, `releaseMatrixState`, `cacheOrPool` et `finalizeStateReleaseTo` (durci par `REV-01` avec `Cap()`). |
| `ANOM-FIB-05` | Moyenne | `internal/fibonacci/common.go` | Vérification `ctx.Err()` entre tâches séquentielles dans `executeTasks` et `executeMixedTasks`. |
| `ANOM-FIB-06` | Moyenne | `internal/fibonacci/cache_config_test.go` | Retrait de `t.Parallel()` sur singleton global, assertions `cache.Config()` réelles et restauration via `defer`. |
| `ANOM-FIB-07` | Mineure | `internal/fibonacci/strategy.go` | Protection de la frontière impaire sub-FFT contre le débordement vers `TransformCache` et pré-chauffage `FFTOnlyStrategy` quand `z != nil`. |
| `ANOM-FIB-08` | Mineure | `internal/fibonacci/calculator.go`, `matrix_framework.go`, `doubling_framework.go`, `calculator_gmp.go` | Vérification `ctx.Err()` sur petits `n` (`0`, `1`, `<= 93`), `reporter(1.0)` sur `n == 0/1`, retrait du code mort ligne 195 de `calculator_gmp.go`. |
| `ANOM-FIB-09` | Mineure | `internal/fibonacci/memory/budget.go` | Support des suffixes `T`/`t` dans `ParseMemoryLimit`. |
| `ANOM-FIB-10` | Mineure | `internal/fibonacci/matrix_ops.go` | Garde de capacité `c.count < len(c.entries)` dans `localFFTCache.get`. |
| `ANOM-FIB-11` | Mineure | `internal/fibonacci/fft.go`, `doubling_framework.go`, `calculator.go` | Nettoyage de `nWords` redondant, `fftInvTransformPolValues(dst *big.Int, ...)`, passage direct de `shouldParallel`, et `fftCacheSkipper` évitant `configureFFTCache` pour GMP. |
| `ANOM-FIB-12` | Mineure | `internal/fibonacci/registry.go`, `testing.go` | Invocation de `creator()` hors `f.mu.Lock()` dans `Get`/`GetAll` ; `select` sur `ctx.Done()` dans `MockCalculator.Calculate`. |
| `ANOM-FIB-13` | Mineure | `internal/fibonacci/fastdoubling_test.go`, `fft_race_test.go` | Correction des cas limites dans `TestShouldParallelizeMultiplication` et `defer transformed.Release()` dans `TestPolValuesClone`. |
| `ANOM-FIB-14` | Mineure | `internal/fibonacci/{fastdoubling,doc,options,matrix_ops,constants,common,...}.go` | Mise à jour des commentaires périmés (complétée exhaustivement par `REV-08`). |

### 2.3 Application, CLI, TUI, calibration et scripts — 43 constats (`PERF-APP-01..09`, `ANOM-APP-01..34`)

#### Performance (`PERF-APP-01` .. `PERF-APP-09`)

| ID | Sévérité | Fichiers | Résolution implémentée |
|---|---|---|---|
| `PERF-APP-01` | Haute | `internal/metrics/indicators.go` | Parcours parallèle stdlib pur (`0` import interne) par blocs fusionnés en tuiles L1 (4 095 chunks) alignés multiple de 3 (32/64 bits) au-dessus de 32 768 chunks (`digitalRoot` + `modPow5` en 1 passe DRAM ; 0 alloc sous le seuil). |
| `PERF-APP-02` | Haute | `internal/format/numbers.go`, `internal/cli/display.go` | `format.WriteNumberString` en streaming par morceaux (tampon 4 KiO pile, 0 alloc) + `bufio.Writer` 256 KiO pour `-c -v` (ramène le pic RAM `-c -v` à `10B` de ~5,6 Go à 256 KiO) ; `FormatNumberString` sur `[]byte` exact. |
| `PERF-APP-03` | Haute | `internal/tui/logs.go`, `ringbuffer.go`, `model.go` | `Ring.Slice` / `SliceInto` en 2 `copy()` contigus (0 modulo), `pushEntry` O(1) et flush viewport commité côté `Model.Update` (supprime le `strings.Join` $O(N)$ à chaque `View()`). |
| `PERF-APP-04` | Moyenne-Haute | `internal/orchestration/lastdigits.go` | `FormatDecimal(value)` subquadratique + `pow10WithContext` annulable + rembourrage zéros direct. |
| `PERF-APP-05` | Moyenne | `internal/orchestration/decimal.go`, `internal/cli/display.go` | `orchestration.TruncatedDecimalPreview` en $O(1)$ pour `-c` sans `-v` (encadrement `big.Float` dirigé à exposant `int64` découplé + CRT parallèle mod $2^{25}\cdot 5^{25}$), remplaçant `FormatDecimal` sur `1B`/`10B`. |
| `PERF-APP-06` | Moyenne | `internal/format/eta.go` | `builder.Grow(length * 3)` dans `ProgressBar` (1 allocation exacte pour les blocs UTF-8 3 octets). |
| `PERF-APP-07` | Moyenne | `internal/calibration/microbench.go`, `adaptive.go` | Fallbacks `config.EstimateOptimal*` dans `microbench.go`, sonde 3 500 mots ajoutée, `quickParallelThresholdsFor` étendu à `32768`/`65536` pour `> 16` cœurs et garde `<= 1`. |
| `PERF-APP-08` | Mineure | `internal/cli/ui.go` | Calcul unique de `utf8.RuneCountInString(line)` dans `progressLine.Draw`. |
| `PERF-APP-09` | Mineure | `cmd/generate-golden/main_test.go` | Mise en cache `sync.Once` de `fibBig(800_000)` et parallélisation de `TestFibBig_FFTBound`. |

#### Anomalies (`ANOM-APP-01` .. `ANOM-APP-34`)

| ID | Sévérité | Fichiers | Résolution implémentée |
|---|---|---|---|
| `ANOM-APP-01` | Haute | `scripts/check.sh` | `ensure_go_toolchain` (auto-détection Go `>= 1.26` + `~/.local/bin`, `--print-go`) pour WSL2 non-interactif. |
| `ANOM-APP-02` | Haute | `scripts/check.sh` | `LC_ALL=C` sur `go tool cover` et `awk` (indépendance à la locale décimale). |
| `ANOM-APP-03` | Moyenne | `Makefile` | Résolution `GO`/`GOFMT` et export `PATH` via `scripts/check.sh --print-go` (validé sans `PATH` manuel lors de `make pgo-profile` et `make bench-baseline`). |
| `ANOM-APP-04` | Moyenne | `Makefile` | Fichiers temporaires atomiques `mktemp` + `mv` sur `bench-baseline` et `bench-versioned`. |
| `ANOM-APP-05` | Mineure | `scripts/check.sh` | Détection étendue de `gmp.h` (`/usr/include/aarch64-linux-gnu`, `/opt/homebrew/include`, `/usr/local/include`). |
| `ANOM-APP-06` | Mineure | `scripts/check.ps1` | Ajout `-CoverageOnly`, auto-détection Go `>= 1.26`, mise à jour commentaires (22 paquets, PS 5.1/7) et nettoyage cosmétique. |
| `ANOM-APP-07` | Mineure | `Makefile` | Ajout `linux-arm64`/`windows-arm64` dans `build-pgo-all` et exclusion `./.understand-anything/*` dans `stats`. |
| `ANOM-APP-08` | Moyenne | `internal/metrics/indicators.go` | Palier `G digits/s` dans `FormatDigitsPerSecond` et gardes `NaN`/`Inf`/négatifs dans les formateurs de débit. |
| `ANOM-APP-09` | Moyenne | `internal/metrics/indicators.go` | Gardes `NaN`/`Inf` et clamp `[0, 1]` dans `ComputeLive`. |
| `ANOM-APP-10` | Mineure | `internal/metrics/indicators.go`, `indicators_test.go` | Indicateurs mathématiques peuplés sur `duration <= 0`, `formatUint128Unpadded(0, 0) -> "0"`, vraies assertions dans `TestGoldenRatioDeviationConverges` et commentaire Binet précisé. |
| `ANOM-APP-11` | Haute | `internal/format/eta.go` | Gardes `length <= 0` et `NaN`/`<0`/`>1` dans `ProgressBar`. |
| `ANOM-APP-12` | Haute | `internal/orchestration/progress.go`, `progress_test.go` | Plafonnement en `float64` avant conversion `time.Duration` dans `capETA` (supprime l'overflow `int64` négatif), gardes `NaN`/`Inf`/bornes d'index dans `Update` et durcissement des tests. |
| `ANOM-APP-13` | Moyenne | `internal/cli/calculate.go` | Garde `len(names) == 0` dans `PrintExecutionMode`. |
| `ANOM-APP-14` | Moyenne | `internal/orchestration/orchestrator.go` | Fallback `NullProgressReporter{}`, garde `nil` dans `HasResultMismatch` et propagation de `firstErrorDuration` vers `HandleError`. |
| `ANOM-APP-15` | Moyenne | `internal/app/calculate.go`, `internal/cli/calculate.go` | Formatage sous-milliseconde de `runLastDigits` délégué à `internal/cli` (`0` arête `arch_test` ajoutée). |
| `ANOM-APP-16` | Moyenne | `internal/app/calculate.go` | `NullProgressReporter{}` actif sous `--machine` (supprime le spinner Braille `\\r`). |
| `ANOM-APP-17` | Mineure-Moyenne | `internal/cli/status.go` | Suppression du double reset ANSI sur annulation avec durée. |
| `ANOM-APP-18` | Mineure-Moyenne | `internal/cli/presenter.go` | Alignement par `utf8.RuneCountInString` dans `PresentComparisonTable`. |
| `ANOM-APP-19` | Mineure-Moyenne | `internal/cli/calibration_reporter.go` | Retrait du `tabwriter` mort et largeur ajustée pour `10000000 bits`. |
| `ANOM-APP-20` | Mineure | `internal/cli/display.go` | Gardes `result == nil`, écriture atomique par fichier temporaire + `os.Rename` pour `-o` (erreurs d'écriture propagées par `REV-11`). |
| `ANOM-APP-21` | Mineure | `internal/format/duration.go`, `numbers.go` | Support des durées négatives dans `FormatExecutionDuration` et du signe `+` dans `FormatNumberString`. |
| `ANOM-APP-22` | Mineure | `internal/progress/{observer,progress,observers}.go` | Snapshot hors `RLock` dans `Notify` (pile `[4]` 0 alloc), gardes `nil` dans `ReportStepProgress`, clamp `[0, 1]` + `NaN` dans `ChannelObserver`. |
| `ANOM-APP-23` | Mineure | `internal/cli/completion/{powershell,escape,registry}.go` | Algorithmes vides, `$prevElement` après espace, erreur wrappée, échappement `\\r`, et `OmitPowerShellSwitch`. |
| `ANOM-APP-24` | Moyenne | `internal/config/{hardware,thresholds}.go`, `internal/app/app.go` | `GOMAXPROCS(0)` dans `hardware.go`, prise en compte de `h.GOARCH` en 32 bits, et `ApplyAdaptiveThresholds` appelé après profil partiel. |
| `ANOM-APP-25` | Moyenne | `internal/config/{config,env}.go` | Acceptation de `"warning"`, normalisation casse/espaces, `TrimSpace` dans `parseBoolEnv`, `errors.Join` dans `applyEnvOverrides`, doc env complétée (normalisation `Completion`/`GCControl` parachevée en `REV-02`). |
| `ANOM-APP-26` | Moyenne | `internal/calibration/{calibration,profile,strategy_complete,strategy_fast,io}.go` | Préservation de `CalibrationTime`, warm-up + `bestFFT` dans `CompleteStrategy`, `os.MkdirAll` dans `SaveProfile`, retries `renameAtomic` Windows uniquement, bornes cache et affichage `"disabled"`. |
| `ANOM-APP-27` | Haute | `internal/tui/{messages,handlers,commands}.go` | Champ `Generation` sur `TickMsg` éliminant la multiplication de boucles tick après reset `r`. |
| `ANOM-APP-28` | Haute | `internal/tui/{handlers,commands}.go` | Appel immédiat à `m.cancel()` sur fin/erreur et annulation de `finalModel` avant tout retour d'erreur dans `Run`. |
| `ANOM-APP-29` | Haute | `internal/tui/sparkline.go` | Gardes `NaN`/`Inf` et borne inférieure `idx >= 0` dans `RenderSparkline`. |
| `ANOM-APP-30` | Moyenne-Haute | `internal/tui/{handlers,chart,commands}.go` | `ChartModel.SetFailed` sur `ExitCode != 0` sans forcer 100 % et journalisation de `MismatchMessage` sur code 3. |
| `ANOM-APP-31` | Moyenne | `internal/tui/styles.go` | Regroupement dans `atomic.Pointer[tuiStyles]` (0 data race). |
| `ANOM-APP-32` | Moyenne | `internal/tui/{model,metrics,chart,logs,ringbuffer}.go` | `"calculating..."` à vitesse 0, `Generation` sur `MemStatsMsg`/`SysStatsMsg`, `clear(r.data)` dans `Ring.Reset`, `max(..., 0)` sur dimensions, alignement runes, `"disabled"` (hauteur viewport parachevée en `REV-09`). |
| `ANOM-APP-33` | Moyenne | `cmd/fibcalc/main.go` | Garde `len(args) > 1` avant `args[1:]`. |
| `ANOM-APP-34` | Mineure-Moyenne | `test/e2e/*_test.go`, `cmd/fibcalc/main_test.go`, `internal/{app,ui,progress,cli}/*_test.go` | Skip build `e2e` en `-short`, garde `ProcessState != nil` + test `Invalid Output Path` réel, retrait des `t.Parallel()` sur mutations globales, nettoyage des tests/code mort. |

### 2.4 Révision contradictoire et certification — 14 constats (`REV-01` .. `REV-14`)

| ID | Sévérité | Propriétaire | Fichiers | Constat et résolution |
|---|---|---|---|---|
| `REV-01` | Moyenne | `bigfft-core` + `fib-engine` | `bigfft/bump.go`, `fibonacci/fastdoubling.go`, `matrix_types.go` | `Remaining()` retournait `len` (reslicé) au lieu de `cap` ; exposition de `(*BumpAllocator).Cap() int` et test `Cap() > maxCachedArenaWords`/`maxArenaPoolWords` + tests Tier-3. |
| `REV-02` | Moyenne | `app-cli-runtime` | `config/config.go`, `cli/completion/completion.go` | Normalisation `strings.ToLower(strings.TrimSpace(...))` de `Completion`, `GCControl`, `LogLevel` et `TUITheme` dans `ParseConfig`, `Validate` et `completion.Generate`. |
| `REV-03` | Mineure-Moyenne | `app-cli-runtime` | `scripts/check.ps1` | Comparaison numérique `[version]::new(major, minor, patch)` dans `Initialize-GoToolchain` (évite l'erreur lexicographique `1.27.10 < 1.27.4`). |
| `REV-04` | Mineure | `bigfft-core` | `bigfft/pool.go`, `bump.go` | Reslice `s = s[:c]` avant `clear(s)` dans les 5 fonctions `release*Slice*` (efface aussi `[len:cap]` sur sous-slices raccourcis). |
| `REV-05` | Mineure | `bigfft-core` | `bigfft/fft_poly.go` | Struct valeur `pointwiseScratch` (`0 alloc/op`) remplaçant la fermeture de cleanup, et garde `completed := false; defer` panic-safe dans `transform`/`invTransform`. |
| `REV-06` | Mineure | `bigfft-core` | `bigfft/doc.go` | Commentaire mis à jour : `≈ 220k bits by default`. |
| `REV-07` | Mineure | `fib-engine` | `fibonacci/matrix_ops.go` | `fftMulSignedPolValues` réutilise `ba.Reset(); px.MulWithBump(py, ba)` sur chemin séquentiel (`ba != nil`) avec test d'équivalence signé. |
| `REV-08` | Mineure | `fib-engine` | `fibonacci/{fastdoubling,doubling_framework,fft_based,constants,common,matrix_framework,memory/*}.go` | Mise à jour exhaustive de tous les commentaires périmés (dont `constants.go:56` → `220,000 bits`). |
| `REV-09` | Mineure | `app-cli-runtime` | `tui/logs.go`, `model.go` | `LogsModel.SyncHeight` + `Model.syncLogsViewportHeight` gardent `m.logs.viewport.Height` synchronisé dans `Update` après `IndicatorsMsg`, resize, reset et avant scroll clavier. |
| `REV-10` | Mineure | `app-cli-runtime` | `tui/handlers.go`, `header.go` | `handleError` appelle `m.chart.SetFailed(elapsed)` ; `HeaderModel.SetDone()` idempotent jusqu'à `Reset()`. |
| `REV-11` | Mineure | `app-cli-runtime` | `cli/display.go`, `app/calculate.go` | Propagation complète des erreurs d'écriture/flush via `WriteQuietResult`/`WriteDisplayResult` vers `ErrWriter` (`ExitErrorGeneric`), signatures publiques préservées. |
| `REV-12` | Mineure | `app-cli-runtime` | `calibration/{adaptive,calibration,profile}.go`, `cli/calculate.go`, `tui/logs.go` | Alignement sur `max(runtime.GOMAXPROCS(0), 1)` (cohérent avec `config/hardware.go`). |
| `REV-13` | Mineure | `app-cli-runtime` | `config/thresholds.go`, `calibration/strategy_complete.go`, `cmd/generate-golden/main.go` | Correction des 3 commentaires périmés/inexacts. |
| `REV-14` | **Critique** | `bigfft-core` + `fib-engine` | `bigfft/fft_cache.go`, `fft_cache_test.go`, `fibonacci/matrix_fft_path_test.go` | **Corruption silencieuse attrapée en certification `100M -algo matrix` (bissectée à `N = 10 445 568`)** : `computePolyKey` omettait `p.M` et les bornes de tranches, créant de faux cache hits lorsque `m1 != m2` produisaient le même `(k, n)` (ex. `(10, 22/23, 48)` et `(12, 43/45, 96)`). Corrigé par séparation de domaine (`cacheKeyDomainNat=0` vs `cacheKeyDomainPoly=1`), hachage de `p.M`, `len(p.A)` et `len(a)` par tranche à `0 alloc/op`, plus tests unitaires et régression `N = 10 445 568`. |

---

## 3. Benchmarks Go (`benchstat`) et profils `pprof`

### 3.1 `benchstat` contrôlé (`a3e9b13` → `5b93e9a`, WSL2 `go1.27.4`, 24 threads)

Protocole `ADR-0015 D7` : `1x` chauffe écartée puis `-count=8 -benchtime=3x` sur hôte calme (`Intel Core Ultra 9 275HX`, `linux/amd64`).

| Benchmark (`-24`) | `sec/op` base → opt (Δ, `p`) | `B/op` base → opt (Δ, `p`) | `allocs/op` base → opt (Δ, `p`) |
|---|---|---|---|
| `FastDoubling/100K` | `122.75µ` → **`86.70µ`** (**`−29,37 %`**, `p=0.000`) | `31.21Ki` → **`15.53Ki`** (**`−50,25 %`**, `p=0.000`) | `29.00` → **`13.50`** (**`−53,45 %`**, `p=0.000`) |
| `MatrixExp/100K` | `221.6µ` → `216.1µ` (`~`, `p=0.195`) | `93.98Ki` → `78.22Ki` (`~`, `p=0.061`) | `111.00` → **`75.50`** (**`−31,98 %`**, `p=0.006`) |
| `FFTBased/100K` | `512.3µ` → **`470.0µ`** (**`−8,27 %`**, `p=0.010`) | `150.9Ki` → `132.3Ki` (`~`, `p=0.065`) | `1266.0` → **`545.0`** (**`−56,95 %`**, `p=0.000`) |
| `FastDoubling/1M` | `1.791m` → `1.808m` (`~`, `p=0.382`) | `422.8Ki` → `291.8Ki` (`~`, `p=0.328`) | `270.0` → **`133.5`** (**`−50,56 %`**, `p=0.000`) |
| `MatrixExp/1M` | `3.944m` → **`3.196m`** (**`−18,95 %`**, `p=0.000`) | `1.552Mi` → `1.527Mi` (`~`, `p=0.442`) | `362.0` → **`214.5`** (**`−40,75 %`**, `p=0.000`) |
| `FFTBased/1M` | `2.485m` → **`2.209m`** (**`−11,08 %`**, `p=0.000`) | `1.613Mi` → **`1.441Mi`** (**`−10,64 %`**, `p=0.000`) | `2.228k` → **`1.026k`** (**`−53,96 %`**, `p=0.000`) |
| `FastDoubling/10M` | `12.89m` → **`11.26m`** (**`−12,59 %`**, `p=0.000`) | `2.746Mi` → `8.983Mi` (`+227,17 %`\*, `p=0.000`) | `1.901k` → **`1.707k`** (**`−10,21 %`**, `p=0.000`) |
| `MatrixExp/10M` | `25.83m` → **`16.60m`** (**`−35,74 %`**, `p=0.000`) | `18.49Mi` → **`15.33Mi`** (**`−17,09 %`**, `p=0.007`) | `3.340k` → **`1.952k`** (**`−41,57 %`**, `p=0.000`) |
| `FFTBased/10M` | `13.50m` → **`11.15m`** (**`−17,41 %`**, `p=0.000`) | `3.068Mi` → `6.828Mi` (`+122,58 %`\*, `p=0.001`) | `3.814k` → **`2.507k`** (**`−34,28 %`**, `p=0.000`) |
| **geomean** | `2.177m` → **`1.834m`** (**`−15,78 %`**) | `757.5Ki` → `781.9Ki` (`+3,22 %`\*) | `652.7` → **`371.9`** (**`−43,01 %`**) |

*\*Hausse attendue de `B/op` à `10M` due au bump worker dans la fenêtre outer-parallel `(1M, 4M]` bits et à `detachedResult`, compensée par `−12,6 %` à `−17,4 %` de latence à `10M` et **`−66,4 %` de `B/op`** à `100M`.*

- **Baseline rafraîchie [`docs/audits/bench-baseline.txt`](bench-baseline.txt)** (`make bench-baseline`, même hôte et commit `5b93e9a`) : geomean **`1.829m`** (`−15,98 %` vs `2.177m`), `B/op` **`727.5Ki`** (`−3,96 %`), `allocs/op` **`369.4`** (`−43,40 %`) — `FastDoubling/100K` `82.41µ`, `1M` `1.828m`, `10M` `10.84m` ; `MatrixExp/100K` `214.6µ`, `1M` `3.155m`, `10M` `16.74m` ; `FFTBased/100K` `497.6µ`, `1M` `2.217m`, `10M` `11.23m`.
- **`100M` (`-count=5 -benchtime=1x`, après chauffe `1x`)** :
  - `FastDoubling/100M-24` : médiane **`91,00 ms/op`** (`min 83,80`, `max 129,86`), `237,9 MB/op`, `7 140 allocs/op`.
  - `FFTBased/100M-24` : médiane **`88,60 ms/op`** (`min 84,85`, `max 97,73`), `230,4 MB/op`, `8 074 allocs/op`.

### 3.2 Profil `pprof 100M` (`FastDoubling/100M`, `-benchtime=5s`) et profil PGO

| Indicateur (`FastDoubling/100M`, `-benchtime=5s`) | Baseline `a3e9b13` | Optimisé `5b93e9a` | Évolution |
|---|---:|---:|---:|
| Opérations / latence moyenne | `49` ops / `111,67 ms/op` | **`69` ops / `79,55 ms/op`** | **`−28,8 %` temps, `+40,8 %` débit** |
| Parallélisme CPU effectif | `525,4 %` (~5,3 / 24 cœurs) | **`802,50 %` (~8,0 / 24 cœurs)** | **`+52,7 %`** |
| Allocations par opération | `124,52 MB/op` / `20 335 allocs/op` | **`41,78 MB/op` / `6 462 allocs/op`** | **`−66,4 %` B/op, `−68,2 %` allocs/op** |
| `NewCalculationArena` (`alloc_space` / op) | `4 138,28 MB` (`84,5 MB/op`, `65,65 %`) | **`1 540,55 MB` (`22,3 MB/op`, `50,11 %`)** | **`−73,6 %` / op** |
| `AcquireBumpAllocator` (`alloc_space` / op) | `883,18 MB` (`18,0 MB/op`, `14,01 %`) | **`223,85 MB` (`3,2 MB/op`, `7,28 %`)** | **`−82,0 %` / op** |
| `allocFermatTemp` + `releaseFermat` (`alloc_objects`) | `43,75 %` + `23,33 %` (`67,08 %`) | **Éliminés du top 15** | **100 % éliminés du top 15** |
| CPU flat `memclrNoHeapPointers` / `memmove` | `5,58 %` / `2,69 %` | **`2,95 %` / `1,32 %`** | **`−47 %` / `−51 %`** |

- **Top CPU flat `100M` (`44,78 s` échantillons / `5,58 s` mural)** : `math/big.addMulVVWW` `47,07 %`, `addVV` `19,27 %`, `subVV` `12,26 %`, `lshVU` `4,80 %`, `memclrNoHeapPointers` `2,95 %`, `basicSqr` `1,67 %`, `memmove` `1,32 %`, `basicMul` `1,16 %`, `takahashiCombineEven` `0,94 %`, `futex` `0,54 %`.
- **Profil PGO régénéré (`FibCPU/cmd/fibcalc/default.pgo`, commit `d92852b`)** : généré via `make pgo-profile` en WSL2 sans `PATH` manuel (`265,84 s`), taille **`402 411` octets** (~393 Kio), `828,66 s` d'échantillons (`312,36 %`), top 8 = `84,25 %` flat (`addMulVVWW` `45,56 %`, `addVV` `13,94 %`, `subVV` `12,10 %`, `lshVU` `6,00 %`, `memclrNoHeapPointers` `2,19 %`, `basicSqr` `1,61 %` / `19,91 %` cum, `futex` `1,46 %`, `memmove` `1,39 %`). Builds `-pgo=cmd/fibcalc/default.pgo` validés sous Windows et WSL2.

---

## 4. Certification fonctionnelle `1M..10B` et validation croisée `FibGPU`

### 4.1 Table mathématique de référence vérifiée

| `N` | Bits exacts | Chiffres décimaux | Notation scientifique | `F(N) mod 10^18` |
|---:|---:|---:|---|---|
| `1 000 000` | `694 241` | `208 988` | `1.953282e+208987` | `996526838242546875` |
| `10 000 000` | `6 942 418` | `2 089 877` | `1.129834e+2089876` | `998673686380546875` |
| `100 000 000` | `69 424 191` | `20 898 764` | `4.737103e+20898763` | `082642167760546875` |
| `1 000 000 000` | `694 241 913` | `208 987 640` | `7.952318e+208987639` | `172326981560546875` |
| `10 000 000 000` | `6 942 419 136` | `2 089 876 403` | `1.413521e+2089876402` | `069175119560546875` |

### 4.2 Matrice fonctionnelle `FibCPU` (sans `GOMEMLIMIT` manuel, binaires PGO)

| Chemin / Algorithme | Plage testée | Résultat | Notes vérifiées |
|---|---|---|---|
| WSL2 `-algo fast -d` | `1M..10B` (5 tailles) | **5/5 PASS** | `10B -d` passe `exit 0` en `O(1)` post-calcul sans OOM (spot-check rejoué sur `5b93e9a` à `100M` et `1B`) |
| Windows `-algo fast -d` | `1M..10B` (5 tailles) | **5/5 PASS** | Spot-check rejoué sur `5b93e9a` (`100M` : `74 ms`) et banc complet `1M..10B` |
| WSL2 `-algo fft -d` | `1M..10B` (5 tailles) | **5/5 PASS** | Parité exacte bits/chiffres/sci/last20 |
| WSL2 `-algo gmp -d` | `1M..10B` (5 tailles) | **5/5 PASS** | Parité exacte sur 5 tailles |
| WSL2 `-algo fast -c` (`[:25]...[-25:]`) | `1M..10B` (5 tailles) | **5/5 PASS** | Aperçu tronqué $O(1)$ (`10B -c` en `9,75 s`, `12 200,4 MiB` RSS) |
| WSL2 `--last-digits 20` | `1M..10B` (5 tailles) | **5/5 PASS** | `2–4 ms` sur toute la plage |
| WSL2 `-algo matrix -d` (`5b93e9a`) | `1M..1B` + `10 445 568`, `44M`, `50M` | **7/7 PASS** | Régression `REV-14` fermée : `10 445 568` (`55 ms`, `7 251 750` bits), `44M` (`174 ms`, `30 546 644` bits), `50M` (`208 ms`, `34 712 095` bits), `100M` (`394 ms`, `610,3 MiB`), `1B` (`4,00 s`, `4 844,6 MiB`) |
| `GODEBUG=gctrace=1` (`wsl-fast-d`) | `100M`, `1B`, `10B` | **3/3 PASS** | **`0` cycle GC pendant le calcul** ; exactement `1` cycle post-calcul à la restauration `GOGC=100` (`1,1–2,3 ms`, `0 %` CPU) |

### 4.3 Certification croisée directe `FibCPU` ↔ `FibGPU` (`5b93e9a`, `--target local`, `0 CU`)

| `N` | Mode `fibgpu` (`--engine cuda-ntt --fibcpu-bin /tmp/fibcalc`) | `bitlen` | `mod10e18` | SHA-256 `"FIBC"` v1 | Drapeaux | `cu_delta` |
|---:|---|---:|---|---|---|---|
| `1 000 000` | `run --export-bin` + `verify --parity` | `694241` | `996526838242546875` | `465629b3b1ae63ef...528cde98ab` | `verified`, `fibcpu_cross_check`, `parity_ok`, `cassini_ok`, `doubling_ok` | `0` |
| `10 000 000` | `run --export-bin` + `verify --parity` | `6942418` | `998673686380546875` | `eecaad085086a1bc...52f603dfc` | `verified`, `fibcpu_cross_check`, `parity_ok`, `cassini_ok`, `doubling_ok` | `0` |
| `100 000 000` | `run --export-bin` + `verify --parity` | `69424191` | `082642167760546875` | `db66424f296e98ac...53c316a711` | `verified`, `fibcpu_cross_check`, `parity_ok`, `cassini_ok`, `doubling_ok` | `0` |
| `1 000 000 000` | `run` cross-check | `694241913` | `172326981560546875` | `c084099bdc04b439...be9290092` | `verified`, `fibcpu_cross_check`, `cassini_ok`, `doubling_ok` | `0` |
| `10 000 000 000` | `run` cross-check | `6942419136` | `069175119560546875` | `725499faec5be51a...93d3d4217` | `verified`, `fibcpu_cross_check`, `cassini_ok`, `doubling_ok` | `0` |

---

## 5. Banc comparatif `FibCPU` (avant → après) vs `FibGPU` (`1M..10B`)

Toutes les exécutions ont été conduites en série sur hôte calme (`W/R` = chauffe / répétitions mesurées), sans `GOMEMLIMIT` manuel pour `FibCPU` et avec `--target local --no-fibcpu` (`0 CU`) pour `FibGPU`.

### 5.1 Évolution `FibCPU` PGO WSL2 `fast -d` (`a3e9b13` → `5b93e9a`)

| `N` | `W/R` | `compute_ms` base méd. | `compute_ms` opt (`min / méd / p95 / max`) | Δ `compute` | `wall_ms` opt méd. (Δ) | RSS max opt (Δ) | `gc` |
|---:|---:|---:|---|---:|---:|---:|---:|
| `1M` | `1/5` | `3,237` | `2,590 / 3,004 / 3,721 / 3,721` | **`−7,2 %`** | `5,675` (`−7,5 %`) | `10,7 MiB` (`−0,9 %`) | `0` |
| `10M` | `1/5` | `19,814` | `14,402 / 14,742 / 15,853 / 15,853` | **`−25,6 %`** | `19,444` (`−16,5 %`) | `28,3 MiB` (`+2,5 %`) | `0` |
| `100M` | `1/5` | `127,330` | `83,211 / 86,040 / 93,346 / 93,346` | **`−32,4 %`** | `93,298` (`−31,1 %`) | **`160,0 MiB`** (**`−27,1 %`**) | `0` |
| `1B` | `1/3` | `1 444,119` | `865,878 / 885,880 / 906,933 / 906,933` | **`−38,7 %`** | `919,002` (`−38,4 %`) | **`1 544,4 MiB`** (**`−43,2 %`**) | `0` |
| `10B` | `1/3` | `14 625,24`\* | **`9 988,193 / 10 662,101 / 10 983,616 / 10 983,616`** | **`−27,1 %`** | **`10 865,414`** (**`−26,9 %`**) | **`10 887,2 MiB`** (**`−26,0 %`**) | **`0`** *(vs 2)* |

*\*Référence `10B` pré-audit : nécessitait `GOMEMLIMIT=24GiB` manuel (`14 860,50 ms` mural, `14 714,3 MiB` RSS, `gc_cycles=2`) et plantait en OOM `31,2 Gio` sous `-d`.*

### 5.2 Tous moteurs `FibCPU` PGO (`wsl-fft-d`, `wsl-gmp-d`, `win-fast-d`)

| Moteur | `N` | `W/R` | `compute_ms` (`min / méd / p95 / max`) | `wall_ms` méd. | RSS / PeakWS max | `gc` |
|---|---:|---:|---|---:|---:|---:|
| `wsl-fft-d` | `1M` | `1/5` | `4,371 / 4,772 / 5,389 / 5,389` | `8,815` | `12,0 MiB` | `0` |
| `wsl-fft-d` | `10M` | `1/5` | `17,920 / 19,312 / 19,541 / 19,541` | `23,241` | `29,8 MiB` | `0` |
| `wsl-fft-d` | `100M` | `1/5` | `103,373 / 106,733 / 109,008 / 109,008` | `116,328` | `168,0 MiB` | `0` |
| `wsl-fft-d` | `1B` | `1/3` | `1 004,099 / 1 016,736 / 1 129,881 / 1 129,881` | `1 052,997` | `1 557,5 MiB` | `0` |
| `wsl-fft-d` | `10B` | `1/3` | `10 763,463 / 10 853,413 / 11 098,568 / 11 098,568` | `11 072,336` | `11 050,3 MiB` | `0` |
| `wsl-gmp-d` | `1M` | `1/5` | `1,474 / 1,616 / 1,897 / 1,897` | `4,316` | `9,3 MiB` | `0` |
| `wsl-gmp-d` | `10M` | `1/5` | `16,534 / 18,084 / 19,032 / 19,032` | `21,295` | `14,5 MiB` | `0` |
| `wsl-gmp-d` | `100M` | `1/5` | `267,778 / 270,319 / 281,627 / 281,627` | `275,641` | `58,4 MiB` | `0` |
| `wsl-gmp-d` | `1B` | `1/3` | `3 007,845 / 3 147,918 / 3 195,336 / 3 195,336` | `3 159,348` | `548,8 MiB` | `0` |
| `wsl-gmp-d` | `10B` | `1/3` | `36 200,125 / 36 803,109 / 36 846,614 / 36 846,614` | `36 870,882` | `4 622,8 MiB` | `0` |
| `win-fast-d` | `1M` | `1/5` | `2,579 / 2,601 / 2,755 / 2,755` | `19,555` | `12,6 MiB` | `0` |
| `win-fast-d` | `10M` | `1/5` | `12,869 / 13,313 / 13,577 / 13,577` | `32,248` | `31,7 MiB` | `0` |
| `win-fast-d` | `100M` | `1/5` | `68,215 / 72,387 / 76,819 / 76,819` | `101,297` | `157,4 MiB` | `0` |
| `win-fast-d` | `1B` | `1/3` | `785,608 / 789,801 / 810,111 / 810,111` | `866,881` | `1 506,9 MiB` | `0` |
| `win-fast-d` | `10B` | `1/3` | **`8 729,211 / 8 795,321 / 8 801,832 / 8 801,832`** | **`9 155,579`** | **`11 156,9 MiB`** | `0` |

### 5.3 Banc `FibGPU` local (`--target local --no-fibcpu`, `0 CU`)

| Moteur `FibGPU` | `N` | `W/R` | `compute_ms` (`min / méd / p95 / max`) | `wall_ms` méd. | RSS hôte max | Statut |
|---|---:|---:|---|---:|---:|---|
| `cpu-flint (T=8)` | `1M` | `1/5` | `1,501 / 1,669 / 1,938 / 1,938` | `5,229` | `6,8 MiB` | `verified=true`, `cu=0` |
| `cpu-flint (T=8)` | `10M` | `1/5` | `6,238 / 6,644 / 12,067 / 12,067` | `11,022` | `11,6 MiB` | `verified=true`, `cu=0` |
| `cpu-flint (T=8)` | `100M` | `1/5` | `48,660 / 49,451 / 57,534 / 57,534` | `71,339` | `76,2 MiB` | `verified=true`, `cu=0` |
| `cpu-flint (T=8)` | `1B` | `1/3` | `486,705 / 500,499 / 521,554 / 521,554` | `629,930` | `635,5 MiB` | `verified=true`, `cu=0` |
| `cpu-flint (T=8)` | `10B` | `1/3` | `6 313,454 / 6 572,833 / 6 705,965 / 6 705,965` | `7 771,586` | `8 630,0 MiB` | `verified=true`, `cu=0` |
| `cpu-flint (T=16)` | `100M` | `1/5` | `53,243 / 54,178 / 57,355 / 57,355` | `73,512` | `76,2 MiB` | `verified=true`, `cu=0` |
| `cpu-flint (T=16)` | `1B` | `1/3` | `536,815 / 543,631 / 618,405 / 618,405` | `648,137` | `635,7 MiB` | `verified=true`, `cu=0` |
| `cpu-flint (T=16)` | `10B` | `1/3` | `6 570,724 / 7 305,956 / 7 314,489 / 7 314,489` | `8 293,195` | `8 630,1 MiB` | `verified=true`, `cu=0` |
| `cuda-ntt` | `1M` | `1/5` | `149,743 / 164,221 / 390,288 / 390,288` | `198,643` | `125,3 MiB` | `verified=true`, `cu=0` |
| `cuda-ntt` | `10M` | `1/5` | `154,204 / 161,340 / 206,255 / 206,255` | `198,478` | `127,1 MiB` | `verified=true`, `cu=0` |
| `cuda-ntt` | `100M` | `1/5` | `159,683 / 161,139 / 202,525 / 202,525` | `202,883` | `137,2 MiB` | `verified=true`, `cu=0` |
| `cuda-ntt` | `1B` | `1/3` | `234,185 / 234,348 / 261,616 / 261,616` | `305,847` | `141,4 MiB` | `verified=true`, `cu=0` |
| `cuda-ntt` | `10B` | `1/3` | `1 012,352 / 1 045,075 / 1 049,782 / 1 049,782` | `1 345,336` | `141,3 MiB` | `verified=true`, `cu=0` |
| `cuda-cufft` | `1M` | `1/5` | `173,397 / 179,799 / 181,788 / 181,788` | `214,327` | `131,0 MiB` | `verified=true`, `cu=0` |
| `cuda-cufft` | `10M` | `1/5` | `186,293 / 195,502 / 201,605 / 201,605` | `234,272` | `132,8 MiB` | `verified=true`, `cu=0` |
| `cuda-cufft` | `100M` | `1/5` | `218,555 / 223,248 / 245,573 / 245,573` | `266,495` | `143,4 MiB` | `verified=true`, `cu=0` |
| `cuda-cufft` | `1B` | `1/3` | `446,164 / 450,108 / 450,727 / 450,727` | `528,661` | `147,6 MiB` | `verified=true`, `cu=0` |
| `cuda-cufft` | `10B` | `1x` | *garde-fou VRAM* (`19,56 Go > 15,78 Go libre`) | — | — | **`exit 4`** (propre, `cu=0`) |

### 5.4 Duel synthétique `FibCPU` vs `FibGPU` (médianes `compute_ms` et ratios)

| `N` | `win-fast` (Go) | `wsl-fast` (Go) | `wsl-gmp` (C) | `cpu-flint` (`T=8`) | `cuda-ntt` (5080) | `wsl-fast` / `flint` (`win` / `flint`) | `wsl-fast` vs `gmp` (`win` vs `gmp`) | `wsl-fast` vs `cuda-ntt` (`win` vs `cuda-ntt`) |
|---:|---:|---:|---:|---:|---:|---|---|---|
| `1M` | `2,60 ms` | `3,00 ms` | `1,62 ms` | `1,67 ms` | `164,22 ms` | `1,80×` (`1,56×`) | `1,86×` (`1,61×`) | **Go `54,7×` plus rapide** (**`63,1×`**) |
| `10M` | `13,31 ms` | `14,74 ms` | `18,08 ms` | `6,64 ms` | `161,34 ms` | `2,22×` (`2,00×`) | **Go `1,23×` plus rapide** (**`1,36×`**) | **Go `10,9×` plus rapide** (**`12,1×`**) |
| `100M` | `72,39 ms` | `86,04 ms` | `270,32 ms` | `49,45 ms` | `161,14 ms` | `1,74×` (**`1,46×`**) | **Go `3,14×` plus rapide** (**`3,73×`**) | **Go `1,87×` plus rapide** (**`2,23×`**) |
| `1B` | `789,80 ms` | `885,88 ms` | `3 147,92 ms` | `500,50 ms` | `234,35 ms` | `1,77×` (**`1,58×`**) | **Go `3,55×` plus rapide** (**`3,99×`**) | GPU `3,78×` (`3,37×`) |
| `10B` | **`8 795,32 ms`** | **`10 662,10 ms`** | `36 803,11 ms` | `6 572,83 ms` | `1 045,08 ms` | **`1,62×`** (**`1,34×`**) | **Go `3,45×` plus rapide** (**`4,18×`**) | GPU `10,20×` (`8,42×`) |

---

## 6. Portes qualité intégrées et limite environnementale Windows

| Porte / Vérification | Environnement | Résultat | Détails mesurés |
|---|---|---|---|
| `bash scripts/check.sh` (sans `PATH` manuel) | WSL2 (`go1.27.4` auto-détecté) | **PASS** (`1m05s`) | `build`/`vet` OK ; `22/22` `-race -shuffle=on -count=1` PASS (`bigfft` `93,8 %`, `fibonacci` `90,8 %`) ; `OK: gmp build tag` (`2,552 s`) ; `golangci-lint v2.15.0` `0 issues.` ; couverture **`93,1 % >= 90,0 %`** ; `govulncheck v1.7.0` `No vulnerabilities found.` |
| `golangci-lint` tags (`gmp`, `purego`) + tests `purego` | WSL2 | **PASS** | `0 issues.` sur `--build-tags=gmp ./...` et `--build-tags=purego ./internal/bigfft/...` ; `go test -tags purego -shuffle=on -count=1 ./internal/bigfft/...` PASS |
| Cross-builds `CGO_ENABLED=0` | `linux/386`, `arm`, `arm64` | **PASS (3/3)** | Compilation intégrale verte |
| Fuzz smoke (`10 s`/cible, 7 cibles) | WSL2 (24 workers) | **PASS (7/7)** | `> 12,5M` exécutions sur `FuzzMul`, `FuzzSqr`, `FuzzFastDoublingConsistency`, `FuzzFastDoublingMod`, `FuzzFFTBasedConsistency`, `FuzzFibonacciIdentities`, `FuzzProgressMonotonicity` — `0` crash |
| Architecture et traçabilité | `go test -count=1 ./internal/` | **PASS** | `TestArchitectureLayering` (**47 arêtes exactes**) + `TestAuditIdentifiersResolve` PASS |
| `scripts/check.ps1` | Windows 11 natif (`go1.27.4`, `gcc.exe`) | **Étapes 1–5 PASS / Étape 6 TLS hôte** | `build`/`vet` OK, `22/22` `-race -shuffle=on -count=1` PASS, `golangci-lint v2.15.0` `0 issues.`, couverture **`93,3 % >= 90 %`** (`93,2 %` en `-CoverageOnly` post-PGO) |

> **Limite environnementale documentée (`govulncheck` sous Windows natif)** : l'étape 6 de `scripts/check.ps1` (`govulncheck v1.7.0`) échoue sur cet hôte Windows avec `Get "https://vuln.go.dev/index/modules.json.gz": tls: failed to verify certificate: x509: certificate signed by unknown authority` (magasin de certificats CA de l'hôte Windows, identique avant et après la campagne). Le contrôle de vulnérabilités reste bloquant dans `scripts/check.ps1` (non desserré) et est vérifié **`No vulnerabilities found.`** par `govulncheck v1.7.0` sous WSL2 sur exactement les mêmes `go.mod`/`go.sum`.

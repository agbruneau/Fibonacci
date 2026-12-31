# ADR-0016: Audit 2026-12-08 — mise à l'échelle F(10B), parallélisme hybride et intégrité du cache FFT

- **Status**: Accepted *(D5 et topologie D6 remplacées par [ADR-0019](0019-native-uint64-stateless-rewrite.md) D1/D3)*
- **Date**: 2026-12-08
- **Deciders**: André-Guy Bruneau (mainteneur)
- **Context source**: `docs/audits/audit-et-bench-2026-12-08.md` *(archivé dans l'historique Git, voir [`docs/audits/INDEX.md`](../audits/INDEX.md))* (`112` constats : `PERF-BIGFFT-01..14`, `ANOM-BIGFFT-01..16`, `PERF-FIB-01..11`, `ANOM-FIB-01..14`, `PERF-APP-01..09`, `ANOM-APP-01..34`, `REV-01..14`). Base : `main` à `a3e9b13` ; arbre certifié à `5b93e9a`.

> **Note historique post-convergence `"FIBC"` v1 (2026-12-09)** : cet ADR conserve l'enregistrement exact des décisions du `2026-12-08` (`47 arêtes`, `7` cibles fuzz). Depuis la migration 100 % binaire `"FIBC"` v1, les chemins décimaux/modulaires (`decimal.go`, `modular.go`, `--last-digits`, `TruncatedDecimalPreview` et `FuzzFastDoublingMod`) ont été remplacés par `internal/fibc` et `scientific.go` (**23 paquets / 48 arêtes**, **6 fuzzers**). Les décisions `D1`, `D2`, `D3`, `D5` et le cœur de `D6` restent pleinement en vigueur.
>
> **Note de mise à jour (`2026-12-28`, jalon `J1` / `ISS-05b`)** : le seuil récursif négacyclique Fermat de `D3` a été recalibré ultérieurement dans `internal/bigfft/fermat.go` de `1 152` à **`704` mots** (`defaultFermatRecursiveFFTThreshold = 704` et `defaultFermatRecursiveFFTSqrThreshold = 704`, via `BenchmarkFermatRecursiveVsKaratsuba` afin que les résidus `F(1B)` `k=15` à `n=768` empruntent la voie récursive). En parallèle, l'ajout de la feuille `internal/oracle` (`TitanCert v1.1`, importée uniquement par `internal/cli`) porte le graphe du module à **`24` paquets / `49` arêtes** dans `internal/arch_test.go`. Le corps historique ci-dessous est conservé intact.
>
> **Note `v6.0.0` (`2026-12-30`, [ADR-0019](0019-native-uint64-stateless-rewrite.md) D1/D3)** : `D1` (pools 64 bits grande taille, pools de pointeurs, bump), `D2` (arène `~2,66×`, `detachedResult`, `EstimateMemory`, `GCController`), `D3` (`maxParallelFFTDepth`, `parallelSteal`, seuil récursif `704` limbes, fenêtre outer-parallel `(1M, 4M]`), `D4` (`sci61` dans `internal/fibc/sci61.go`) et la détection `GOMAXPROCS`/Go `>= 1.26` de `D6` sont conservés dans `internal/{arith,fib,fibc}` sans état global. En revanche, `D5` (cache global LRU `TransformCache`) est remplacé par `LocalFFTCache` par opération matricielle (`internal/arith/fft_plan.go`) et le graphe `D6` est réduit à `9` packages / `7` arêtes.

## Context

L'audit précédent (`ADR-0015`, `v5.1.0`) avait doublé la vitesse de `FibCPU` sur `100K..100M` sur 2 vCPUs, mais la montée en charge vers **`F(1B)`** et **`F(10B)`** sur une station hybride 24 threads (`Intel Core Ultra 9 275HX`, 8 P-cores + 16 E-cores) a exposé cinq goulets d'étranglement et limites critiques :

1. **Mémoire et pression GC à `1B..10B`** : `CalculationArena` à `10 × wordsNeeded` (`8,08 Gio` à `10B`, 65,65 % d'`alloc_space` à `100M`) + copie profonde de sortie (`+828 Mio`), `fftBump` dimensionné à `2 × wordsNeeded` (`6,50 Gio`), pools `wordSlicePools` plafonnés à `16M` mots (`128 MiB`, 100 % miss sur `1B..10B`), et `EstimateMemoryUsage` linéaire à `180×` prédisant `145,5 Gio` à `10B` (imposant un `GOMEMLIMIT=24GiB` manuel et déclenchant `gc_cycles=2`).
2. **Sous-utilisation des cœurs hybrides** : `maxParallelFFTDepth = 3` plafonnait la descente FFT à 8 goroutines (~2,2/24 cœurs à `10M` et ~5,3/24 cœurs à `100M` sous `pprof`), le découpage statique bloquait les P-cores derrière les E-cores, le seuil récursif négacyclique `1800` mots laissait `F(10B)` étape 1 (`n=1792`) en Karatsuba, et `ParallelFFTThreshold = 5_000_000` sérialisait `10M` tout en dupliquant les tampons géants à `10B`.
3. **Crash OOM sur `F(10B) -d`** : `FormatScientific128` rejetait tout entier dépassant `big.MaxExp - 1024` (~`2,147×10^9` bits, `F(10B)` = `6,942×10^9` bits), forçant un repli vers `FormatDecimalFast` (OOM `31,2 Gio`) ; `-c` tronqué et `-c -v` matérialisaient aussi inutilement toute la chaîne décimale.
4. **Collision silencieuse de clé dans `TransformCache` (`REV-14`)** : détectée lors de la certification `100M -algo matrix` (bissectée à `N = 10 445 568`), où deux `Poly` découpés avec des largeurs `m1 != m2` produisant le même `(k, n)` produisaient la même clé `maphash`.
5. **Fiabilité runtime et outillage** : 34 anomalies CLI/TUI/calibration/scripts (auto-détection Go `>= 1.26` en WSL2 non-interactif, timers/fuites/races TUI, `GOMAXPROCS(0)`, erreurs d'écriture `-q`/`-o`).

## Decision

| # | Domaine | Décision | Remplace / précise |
|---|---|---|---|
| **D1** | **Pools 64 bits grande taille, allocateur bump et zéro boxing (`bigfft`)** | Ajouter un recycleur 64 bits dédié **`largeWordPools`** (20 classes quart d'octave `20M..512M` mots, écart `<= 25 %`, `New: nil` sans pré-chauffage, désactivé en 32 bits) piloté par le hint scopé **`ReserveLargeWordCap(words) func()`**. Étendre `natSlicePools`/`fermatSlicePools`/`bumpFermatSlicePools` jusqu'à `k=18` (`262 144`), passer les pools en pointeurs (0 boxing SA6002), reslicer `s[:cap]` avant `clear(s)` (`REV-04`), classer `bumpAllocatorPools` en 4 paliers (`4K/64K/1M/16M`), ajouter `ba.save/restore`, découpage 3 indices `[lo:hi:hi]`, **`EstimateTransformBumpCapacity`**, **`PolyFromIntPooled`** et **`(*BumpAllocator).Cap()`** (`REV-01`). | Étend `ADR-0007`, `ADR-0015` |
| **D2** | **Arène `~2,66×`, handoff `detachedResult`, `EstimateMemoryUsage` plafonné et `GCController` monotone** | Réduire chaque slot intérieur de `CalculationArena` à `w/2 + w/32 + 512` (`5` slots `≈ 2,66× F(n)`, portable via `bits.UintSize`) et allouer la sortie finale (`i == 0`) hors arène avec transfert zéro-copie **`detachedResult`** (deep-copy préservée pour tout autre `src`). Recalibrer `EstimateMemoryUsage` avec plafonds physiques sur les deux sous-systèmes bornés (`cacheMaxBytes = 512 MiB`, `overheadPoolWarmMaxBytes = 768 MiB` → `15,8 GiB` à `10B`, identique à `100K..50M`). Rendre `GCController` monotone (`gcAppliedLimit`), idempotent (`begun atomic.Bool`) et fidèle en mode mixte (`gcAggressivePending`). **Supprime tout besoin de `GOMEMLIMIT` manuel jusqu'à `F(10B)` (`gc_cycles = 0`).** | Remplace `ADR-0009 R4` (`10×`) et `ADR-0015 D4` ; étend `ADR-0005` et `ADR-0015 D5` |
| **D3** | **Parallélisme FFT hybride, récursion négacyclique et fenêtre outer-parallel `(1M, 4M]`** | Initialiser `maxParallelFFTDepth = max(3, ceil(log2(GOMAXPROCS)))` (`5` sur 24 threads, garde `minDeepParallelWords = 4096`), adopter le work-stealing atomique `parallelSteal` pour équilibrer P-cores/E-cores, exécuter les FFT négacycliques internes sur bump worker avec `fourierSequential` (`0 alloc/op`, `0` contention sémaphore), abaisser `defaultFermatRecursiveFFTThreshold` à **`1 152` mots**, relever `fftSizeThreshold[15]` à **`900<<20`**, aligner `DefaultParallelThreshold = 16384` et `DefaultStrassenThreshold = 1024`, et borner le parallélisme FFT externe à **`(ParallelFFTThreshold = 1M, ParallelFFTMaxBits = 4M]` bits** (calibré empiriquement sur `1M..10B`). | Complète `ADR-0015 D2/D6` |
| **D4** | **Métadonnées `-d`, aperçu `-c` en $O(1)$ et streaming `-c -v` à l'échelle `10B`** | Remplacer les calculs exposant `big.Float` par **`sciFloat{mant big.Float, exp int64}`** normalisé `[0.5, 1)` + table `pow10Pow2Lo/Hi` 61 bits à arrondi dirigé (`formatScientific128Top`), portant `-d` en $O(1)$ jusqu'à `bitLen < 7,66×10^18`. Ajouter **`orchestration.TruncatedDecimalPreview`** (encadrement `big.Float` + CRT $2^{25}\cdot 5^{25}$) pour `-c` tronqué en $O(1)$, `format.WriteNumberString` en streaming 4 KiO + `bufio` 256 KiO pour `-c -v`, et paralléliser `internal/metrics` (tuilage L1 multiple de 3, stdlib pure). | Étend `ADR-0015 D3` |
| **D5** | **Séparation de domaine et encadrement de longueurs dans `TransformCache` (`REV-14`)** | Séparer les domaines de hachage `maphash` (`cacheKeyDomainNat = 0` pour `computeCacheKey`, `cacheKeyDomainPoly = 1` pour `computePolyKey`), inclure `p.M`, `len(p.A)` et chaque `uint64(len(a))` avant `writeNat(a)` à `0 alloc/op`, plafonner `FFTCacheMaxBytesCap = 512 MiB` et copier hors `tc.mu.Lock()`. | Corrige `REV-14` ; précise `ADR-0010 R1` |
| **D6** | **Gouvernance, cohérence `GOMAXPROCS` et isolation monorepo** | Préserver strictement les **47 arêtes exactes** (`internal/arch_test.go`, `internal/metrics` feuille pure), unifier la lecture CPU sur `max(runtime.GOMAXPROCS(0), 1)`, doter `scripts/check.sh`, `Makefile` et `scripts/check.ps1` d'une auto-détection Go `>= 1.26` (comparaison numérique `[version]`), et garder `FibGPU/` et `FibPolyglotte/` strictement vierges. | Maintient `ADR-0014 D4`, `ADR-0015 D3` |

## Vérifications mesurées (`5b93e9a`)

- **`benchstat` Go (`a3e9b13` → `5b93e9a`, WSL2 `go1.27.4`, 24 threads)** : geomean **`−15,78 %` en `sec/op`** (`−15,98 %` sur la baseline rafraîchie [`bench-baseline.txt`](../audits/bench-baseline.txt)) et **`−43,01 %` en `allocs/op`** (`MatrixExp/10M` `−35,74 %`, `FastDoubling/100K` `−29,37 %`, `FFTBased/10M` `−17,41 %`, `FastDoubling/10M` `−12,59 %`).
- **Profil `pprof 100M` (`FastDoubling/100M`, `-benchtime=5s`)** : `111,67 → 79,55 ms/op` (`−28,8 %`), parallélisme `525,4 % → 802,5 %` (`+52,7 %`), `B/op` `−66,4 %`, `allocs/op` `−68,2 %`, `allocFermatTemp`/`releaseFermat` éliminés du top 15.
- **CLI PGO `1M..10B` sans `GOMEMLIMIT` manuel** :
  - `wsl-fast-d` : `100M` **`86,04 ms`** (`−32,4 %`, RSS `−27,1 %`), `1B` **`885,88 ms`** (`−38,7 %`, RSS `−43,2 %`), `10B` **`10,662 s`** (`−27,1 %`, RSS `10,63 GiB` `−26,0 %`, **`gc_cycles = 0`** vs `2`).
  - `win-fast-d` : `100M` **`72,39 ms`**, `1B` **`789,80 ms`**, `10B` **`8,795 s`** (`10,90 GiB`, `gc_cycles = 0`) — à **`1,34×`** de `cpu-flint (T=8)` et **`4,18×` plus rapide** que `wsl-gmp`.
- **Certification croisée `FibGPU`** (`--target local`, `0 CU`) : **`5/5` PASS** sur `1M..10B` (parité SHA-256 `"FIBC"` v1 exacte) et `7/7` PASS sur `matrix -d` (`1M..1B` + régressions `REV-14`).

## Consequences

### Positive

- `F(10B)` s'exécute de bout en bout (`-d`, `-c`, `--last-digits`) sur Windows et WSL2 sans aucun réglage manuel `GOMEMLIMIT`, avec `0` cycle GC pendant le calcul et `-26 %` à `-43 %` de RSS sur `100M..10B`.
- La classe entière de collisions de `TransformCache` à `m1 != m2` (`REV-14`) est fermée à coût zéro allocation.
- Les 47 arêtes de Clean Architecture, la portabilité 32 bits (`386`/`arm`), `-tags purego` et `-tags gmp` restent verts avec `0` finding `golangci-lint v2.15.0`.

### Negative / Trade-offs

- **Hausse locale de `B/op` à `10M`** (`FastDoubling/10M` `2,75 → 6,18–8,98 MiB`, `FFTBased/10M` `3,07 → 6,80–6,83 MiB`) : provient du bump worker dans la fenêtre outer-parallel `(1M, 4M]` bits et du résultat final détaché ; compensée par `−12,6 %` à `−17,4 %` de latence à `10M` et `−66,4 %` de `B/op` à `100M`.
- **Quatre nouvelles API exportées sur `internal/bigfft`** (`EstimateTransformBumpCapacity`, `PolyFromIntPooled`, `ReserveLargeWordCap`, `(*BumpAllocator).Cap`) : toutes restent internes au module (`internal/`) et couvertes par tests unitaires et `-race`.
- **Spécialisation matricielle `Q^(2^i)`** : le raccourci 3 produits (`isFibSymMatrix`) et 2 carrés (`knownFibDet`) accélère `MatrixExp/10M` de `−35,7 %`, tout en laissant Strassen/4-produits intacts pour les matrices arbitraires.

### Risks and Mitigations

- **Aliasing mémoire sur `detachedResult` ou `BumpAllocator`** : `overLimit` évalué avant `clearStateAliases`, vérification de `Cap()` (et non `Remaining()`, `REV-01`), découpage 3 indices `[lo:hi:hi]`, tests de régression dédiés et `7/7` cibles fuzz (> 12,5M exécutions).
- **Rétention mémoire de `largeWordPools`** : `sync.Pool` avec `New: nil` récupérable au premier GC, jamais préchauffé par `PreWarmPools`, hint scopé systématiquement libéré via `defer release()`, désactivé sur 32 bits.
- **Portabilité 32 bits (`386`/`arm`) et `-tags purego`** : vérifiée par cross-builds `CGO_ENABLED=0` et suite `go test -tags purego -shuffle=on`.

## Alternatives Considered

- **Étendre `wordSlicePools` en puissances de 4 (`64M`/`256M` mots)** — rejeté : jusqu'à 4× de surallocation (fragmentation 400 %) et `PreWarmPools` préallouerait `~12 Gio` dès l'entrée FFT ; remplacé par `largeWordPools` en quarts d'octave (`<= 25 %`, `New: nil`).
- **Activer le parallélisme FFT externe sans plafond (`1M..500M` ou `1M..∞`)** — rejeté sur preuve empirique (`10B` passait à `11,24 s` / `13,11 GiB` en `1M..500M` et jusqu'à `25,2 GiB` sans plafond, contre `10,21–10,66 s` / `10,88 GiB` en `(1M, 4M]`).
- **Ajouter `k=17`/`k=18` dans `fftSizeThreshold` plutôt qu'abaisser `defaultFermatRecursiveFFTThreshold`** — rejeté sur mesure : `k=16` avec FFT négacyclique récursive bump-hosted (`1152` mots) bat `k=17` de ~35–50 % à `n=3328` avec −23 % de RAM.
- **Laisser `computePolyKey` compatible avec `computeCacheKey` sans `p.M`** — rejeté : mathématiquement faux dès que deux découpages `m1 != m2` tombent sur le même `(k, n)` (`REV-14`).

## References

- Rapport complet et tableaux bruts : `docs/audits/audit-et-bench-2026-12-08.md` *(archivé dans l'historique Git, voir [`docs/audits/INDEX.md`](../audits/INDEX.md))*
- Baseline rafraîchie : [`docs/audits/bench-baseline.txt`](../audits/bench-baseline.txt)
- Index des audits : [`docs/audits/INDEX.md`](../audits/INDEX.md) *(l'ancien `docs/audits/HISTORY.md` est archivé dans l'historique Git)*
- Guide de performance : [`docs/PERFORMANCE.md`](../PERFORMANCE.md)
- Related ADR(s) : [ADR-0002](0002-recover-strategy.md), [ADR-0005](0005-gc-control-concurrent.md), [ADR-0007](0007-pool-pointer-vs-value.md), [ADR-0009](0009-audit-2026-07-cleanup-and-rejected-fib05.md), [ADR-0010](0010-audit-2026-09-decisions.md), [ADR-0014](0014-suivi-2026-10-decisions.md), [ADR-0015](0015-perf-audit-2026-12-decisions.md)

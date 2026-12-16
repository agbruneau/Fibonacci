# Approche 1 — FibCalc (`FibCPU/`)

> **Dossier d'architecture globale (SAD)** · [SAD global](README.md) · **Approche 1 — FibCPU (ici)** · [Approche 2 — FibPolyglotte](approche-2-fibpolyglotte.md) · [Approche 3 — FibGPU](approche-3-fibgpu.md) · [Approche 4 — FibCPUGPU](approche-4-fibcpugpu.md) · [Analyse comparative et décision](analyse-comparative-et-decision.md) · [Présentation HTML](presentation.html) · [Atlas interactif](atlas/index.html)
>
> **Monorepo `agbruneau/Fibonacci`** · Module Go `github.com/agbruneau/Fibonacci/FibCPU` · État vérifié : **`ADR-0017` (moteur hybride Fermat + NTT 3×64 bits `5-smooth` jusqu'à `100B`) + convergence `"FIBC"` v1 (`100 %` binaire, `0 unsafe`)** · Licence Apache 2.0 (cœur `bigfft` sous BSD-3-Clause, voir [`FibCPU/NOTICE`](../FibCPU/NOTICE)).

---

## 1. Rôle et philosophie architecturale

[`FibCPU/`](../FibCPU/README.md) (binaire `fibcalc`, issu du dépôt d'origine `agbruneau/FiboGo`) est le volet **calculateur CPU haute performance en Go pur** du monorepo. Il utilise le calcul exact de $F(n)$ comme banc d'essai pour combiner trois disciplines dans un même dépôt :

- **Algorithmique asymptotique 100 % binaire** : comparer plusieurs familles d'algorithmes en $O(\log n)$ opérations sur grands entiers (`fast`, `matrix`, `fft`, plus `gmp` optionnel), avec sortie binaire canonique `"FIBC"` v1 (`-format bin`), notation scientifique `O(1)` (`-format sci`, `-precision 1..34`) et listes/plages en streaming (`-list`, `-range`). Toute sortie décimale base 10 et `-last-digits` ont été supprimés pour aligner le module sur le contrat binaire du monorepo.
- **Ingénierie de performance Go pur jusqu'à `100B` ([`ADR-0016`](../FibCPU/docs/adr/0016-audit-2026-12-08-scale-10b-decisions.md), [`ADR-0017`](../FibCPU/docs/adr/0017-hybrid-fermat-ntt-scale-100b.md))** : moteur hybride combinant la FFT de Fermat en place (`<= 192M` mots, `100K..10B` à `gc=0`) et la NTT 4-step 3×64 bits `5-smooth` (`> 192M` mots : `50B`/`100B` en mode **Direct** `~40,4 Gio` ou **Compact** Karatsuba `<= 31,4 Gio` sous `--memory-limit < 48G`), arène contiguë `~2,66×` + `detachedResult`, recycleur 64 bits `largeWordPools`, transition mémoire `DiscardBumpAllocator`/`PurgeLargeWordPools`/`releaseArenaBeforeGiantFinal`, `GCController` monotone sans pause STW, work-stealing `parallelSteal`, auto-calibration et PGO.
- **Méthode logicielle stricte** : Clean Architecture à dépendances unidirectionnelles gardées mécaniquement par test (**23 paquets, 48 arêtes**, `0` `//nolint`/`//nosec`, `0` `unsafe`), registre formel de **17 ADR** ([`docs/adr/`](../FibCPU/docs/adr/)), porte qualité locale bloquante et discipline probante où chaque gain chiffré repose sur un artefact daté ([`docs/audits/INDEX.md`](../FibCPU/docs/audits/INDEX.md)).

Le module cible **Go 1.26.1+** ([`go.mod`](../FibCPU/go.mod), sans directive `toolchain`) et s'exécute comme un binaire autonome sans service externe, ni réseau, ni base de données : seules les interfaces OS (signaux, compteurs CPU/mémoire), le système de fichiers (profil de calibration JSON, export `-o`, profils `pprof`) et, en option, `libgmp` via `-tags gmp` franchissent sa frontière ([`docs/architecture/system-context.md`](../FibCPU/docs/architecture/system-context.md)).

---

## 2. Architecture logicielle et couches

### 2.1 Découpage en couches et invariants vérifiés

Le module compte **23 paquets Go** (`21` de production, `139` fichiers `.go` de production pour **`27 127` LOC** et `143` fichiers `*_test.go` pour **`38 176` LOC**, incluant `23` sources `bigfft` et `internal/fibc`) reliés par **48 arêtes d'import internes directes** exactes ([`internal/arch_test.go`](../FibCPU/internal/arch_test.go), [`docs/architecture/dependency-graph.md`](../FibCPU/docs/architecture/dependency-graph.md)).

La chaîne principale suit l'ordre strict :

`cmd/fibcalc` → `internal/app` → `internal/orchestration` → `internal/fibonacci` → `internal/bigfft`

Deux invariants structurants encadrent ce graphe :

1. **Isolation du domaine et des feuilles** : `internal/bigfft`, `internal/fibc` et `internal/fibonacci/fibmath` n'importent aucun paquet interne. `internal/cli` et `internal/tui` n'importent jamais `internal/fibonacci` : les types `Calculator` et `Options` leur parviennent par `internal/orchestration`, tandis que l'encodage/décodage `"FIBC"` v1 passe par l'arête dédiée `internal/cli → internal/fibc` (48e arête ajoutée lors de la convergence binaire). `internal/config` est un frère d'`orchestration` (n'importe ni `fibonacci` ni `bigfft`).
2. **Liste blanche exhaustive exécutée par `go test`** : [`internal/arch_test.go`](../FibCPU/internal/arch_test.go) (`TestArchitectureLayering`, [`ADR-0014`](../FibCPU/docs/adr/0014-suivi-2026-10-decisions.md) D4) interroge `go list` sur tous les paquets de production et échoue si une arête manque à `allowedImports`, si une arête listée n'existe plus ou si un nouveau paquet n'est pas classifié. Il s'agit d'une garde de **test** (le paquet `internal` ne contient aucun fichier hors `*_test.go`).

```mermaid
flowchart TD
    subgraph Entree["Points d'entrée et outillage"]
        Main["cmd/fibcalc (CLI / TUI)"]
        Golden["cmd/generate-golden (oracle indépendant, 0 import interne)"]
    end

    subgraph AppLayer["Couche Application"]
        App["internal/app (composition root, cycle de vie, dispatch)"]
        Config["internal/config (flags, FIBCALC_*, heuristiques)"]
        Calib["internal/calibration (profils v5, microbench, balayages)"]
    end

    subgraph Presentation["Couche Présentation"]
        CLI["internal/cli (spinner, sortie none|bin|sci, -list/-range, export -o)"]
        Comp["internal/cli/completion (bash, zsh, fish, powershell)"]
        TUI["internal/tui (Bubble Tea Elm, runtime/metrics)"]
    end

    subgraph UseCase["Couche Orchestration"]
        Orch["internal/orchestration (errgroup, agrégation, comparaison)"]
    end

    subgraph Domain["Couche Domaine et Noyau"]
        Fib["internal/fibonacci (Takahashi, Matrix, FFT, GMP)"]
        Mem["internal/fibonacci/memory (arène ~2,66x, GCController, budget 10B..100B)"]
        FMath["internal/fibonacci/fibmath (GrowthFactor, BitsFor, 93)"]
        FFT["internal/bigfft (Fermat <=192M + NTT 3x64b 5-smooth >192M, sci O(1))"]
    end

    subgraph Feuilles["Paquets feuilles transverses"]
        FIBC["internal/fibc (codec FIBC v1 256 KiB 4x, 0 unsafe, 0 import interne)"]
        Leaves["apperrors · progress · clock · format · metrics · ui · testutil"]
    end

    Main --> App
    Main --> Leaves
    App --> Config
    App --> Calib
    App --> Orch
    App --> CLI
    App --> Comp
    App --> TUI
    App --> Fib
    App --> Mem
    App --> Leaves

    CLI --> Orch
    CLI --> Config
    CLI --> Calib
    CLI --> FIBC
    CLI --> Leaves
    TUI --> Orch
    TUI --> Config
    TUI --> Leaves

    Orch --> Fib
    Orch --> Mem
    Orch --> Leaves
    Calib --> Fib
    Calib --> FFT
    Calib --> Config
    Calib --> Leaves
    Config --> Mem
    Config --> Leaves

    Fib --> FFT
    Fib --> Mem
    Fib --> FMath
    Fib --> Leaves
    Mem --> FMath
```

### 2.2 Inventaire des paquets (23 paquets)

| Couche | Paquets | Responsabilité vérifiée |
|---|---|---|
| Entrée & outillage | `cmd/fibcalc`, `cmd/generate-golden`, `test/e2e` | Binaire principal (`run()` testable + codes POSIX) ; générateur golden autonome (`math/big` itératif, 0 import interne) ; tests boîte noire du binaire (`bin`, `sci`, `list`, `range`, erreurs). |
| Application | `internal/app`, `internal/config`, `internal/calibration` | Racine de composition (`Application`, `AppOption`/`WithFactory`), dispatch des modes (`completion` → `calibrate` → `auto-calibrate` → `tui` → `calculate`), cascade de configuration (aucun positionnel toléré) et calibration v5. |
| Orchestration | `internal/orchestration` | Sélection des calculateurs, exécution directe (1 calculateur) ou `errgroup` (`-algo all`), comparaison `big.Int.Cmp`. |
| Domaine | `internal/fibonacci`, `internal/fibonacci/memory`, `internal/fibonacci/fibmath`, `internal/bigfft` | Algorithmes, frameworks de boucle, stratégies, fabrique `DefaultFactory`, gestion mémoire/GC et budget par morceaux (`10B..100B`), moteur hybride FFT Schönhage-Strassen + NTT 3×64b `5-smooth` (`> 192M` mots), `largeWordPools` et formateur scientifique `O(1)` (`scientific.go`). |
| Présentation | `internal/cli`, `internal/cli/completion`, `internal/tui` | Rendu terminal (`-format none\|bin\|sci`, `-precision 1..34`, `-list`, `-range`, export atomique `-o`), générateurs de complétion shell, tableau de bord TUI Bubble Tea. |
| Feuilles | `internal/fibc`, `internal/apperrors`, `internal/progress`, `internal/clock`, `internal/format`, `internal/metrics`, `internal/ui`, `internal/testutil`, `internal` | Codec binaire `"FIBC"` v1 en streaming (`StreamWriter` `256 KiB` déroulé `4×`, `0 unsafe`, `ReadFrame`/`ReadBigInt`) ; erreurs typées et codes de sortie ; observer de progression ; horloge haute résolution ; formatage ; indicateurs zéro-alloc ; thèmes (`NO_COLOR`) ; utilitaires de test ; sentinelle d'architecture. |

### 2.3 Contrat CLI, format `"FIBC"` v1, TUI et codes de sortie

- **Contrat CLI binaire (`cmd/fibcalc`, `internal/config`, `internal/cli`)** :
  - Aucun argument positionnel accepté (`fibcalc 100` quitte avec code `4`). Priorité : flags CLI > variables `FIBCALC_*` > profil de calibration v5 > heuristiques matérielles > valeurs par défaut.
  - Calcul d'un terme (`-n <uint64>`, défaut `100000000`), plage contiguë (`-range A..B`) ou liste (`-list N`, `-list A..B`, `-list n1,n2,...`, mutuellement exclusif avec `-range`).
  - Formats : `-format none|bin|sci` (défaut `none`), `-precision 1..34` (défaut `7` pour `sci`). Sans `-o`, `-format bin` et `-format sci` écrivent directement le flux brut sur `stdout` sans bannière ; avec `-q`, un calcul unique sans `-format` explicite émet `sci` ; en mode liste, `-o` sans `-format` explicite écrit en `bin` (`"FIBC"` v1).
  - Les anciens chemins décimaux base 10 (`FormatDecimalFast`, `-last-digits K`, relais `internal/fibonacci/decimal.go` et `internal/orchestration/decimal.go`) ont été supprimés.
- **Codec `"FIBC"` v1 (`internal/fibc`, [`ADR-0017`](../FibCPU/docs/adr/0017-hybrid-fermat-ntt-scale-100b.md) D5)** : en-tête canonique 24 octets LE (`"FIBC"`, `version = 1`, `n`, `bitlen` avec `bitlen == 0` ssi `n == 0`) suivi de `L = 0` ou `(bitlen - 1)/64 + 1` limbes `uint64_le` (LSW-first, limbe de tête non nul, contrôle de débordement `24 + 8*L`, rejet d'octets parasites dans `ReadBigInt`). L'écriture streaming utilise un tampon `256 KiB` et des lots de `4 096` mots (`32 KiB`) déroulés `4×` sur `binary.LittleEndian.PutUint64` (`0 unsafe`, `10B` binaire ramené de `13,56 s` à `9,97 s` WSL2). Les listes et plages en streaming sont une concaténation directe de trames auto-cadrées (`StreamWriter` / `ReadFrame`).
- **Interfaces orientées consommateur** ([`docs/architecture/patterns/interface-hierarchy.md`](../FibCPU/docs/architecture/patterns/interface-hierarchy.md)) : `orchestration.CalculatorSource`, `app.CalculatorRegistry`, `ProgressReporter`, `ResultPresenter`, `ErrorHandler`, `fibonacci.Calculator` / `CoreCalculator` (décorateur `FibCalculator` avec chemin rapide $n \le 93$), `Multiplier` / `DoublingStepExecutor` et `calibration.Reporter`.
- **TUI et journalisation** : en mode `-tui`, `internal/tui` applique le cycle Elm de Bubble Tea, échantillonne `runtime/metrics` toutes les 500 ms sans pause STW (garanti par garde AST anti-`ReadMemStats`) et mesure l'hôte via `gopsutil/v4`. `--log-level` (`off|error|warn|info|debug`) injecte un `*slog.Logger` sur `stderr`.
- **Erreurs typées et codes de sortie POSIX** ([`internal/apperrors/errors.go`](../FibCPU/internal/apperrors/errors.go)) : `0` (`ExitSuccess`), `1` (`ExitErrorGeneric`), `2` (`ExitErrorTimeout`, `context.DeadlineExceeded`), `3` (`ExitErrorMismatch`, divergence `-algo all`), `4` (`ExitErrorConfig`, flags, positionnel, budget mémoire ou `N` non adressable `> 2^48`), `130` (`ExitErrorCanceled`, `SIGINT`/`SIGTERM`).

---

## 3. Algorithmes et optimisations

### 3.1 Calculateurs

| Mode (`-algo`) | Algorithme vérifié | Particularités `ADR-0015` / `ADR-0016` |
|---|---|---|
| `fast` | **Fast Doubling de Takahashi** (`DoublingFramework` + `AdaptiveStrategy`) | Préfixe MSB pur `uint64` (`advanceUint64Prefix`), **2 carrés par bit intérieur** (`takahashiCombine` parallèle en 2 passes, [`ADR-0017`](../FibCPU/docs/adr/0017-hybrid-fermat-ntt-scale-100b.md)), **1 produit au bit final** `i == 0` quelle que soit la parité. Bascule `math/big` → Fermat FFT dès `220 000` bits ($n = 633\,790$) → **NTT 3×64 bits `5-smooth`** au-delà de **`192M` mots** (`~F(17,7B)` : `50B`/`100B`, modes Direct / Compact). |
| `matrix` | **Exponentiation matricielle** $Q^{n-1}$ (`MatrixFramework`, LSB → MSB) | Spécialisation $Q^{2^i}$ en **3 produits (`isFibSymMatrix`) et 2 carrés (`knownFibDet`)** (`−35,7 %` sur `MatrixExp/10M` dans [`ADR-0016`](../FibCPU/docs/adr/0016-audit-2026-12-08-scale-10b-decisions.md)), tout en préservant Strassen-Winograd (6 produits) et 4 produits pour les matrices arbitraires ; `localFFTCache` et tableaux de tâches à 0 échappement tas. |
| `fft` | **FFT-Based Doubling** (`DoublingFramework` + `FFTOnlyStrategy`) | Même boucle Takahashi que `fast`, FFT forcée à chaque étape ; partage `stateCache`, `largeWordPools` et le parallélisme de `fast`. |
| `gmp` (`-tags gmp`) | **Takahashi sur GNU MP** (`internal/fibonacci/calculator_gmp.go`, `github.com/ncw/gmp`) | Boucle autonome à 2 carrés + 1 produit final sur `*gmp.Int` avec préfixe `uint64` et rotation de pointeurs (zéro copie `.Set()`), préservant annulation et progression. Auto-enregistré via `init()` dans `taggedRegistrations`. |
| `all` *(défaut)* | **Validation croisée parallèle** | Lance tous les calculateurs enregistrés en parallèle via `errgroup` et compare les résultats par `big.Int.Cmp` (code `3` sur discordance). |

Pour $n \le 93$ (`fibmath.MaxUint64Index`), `FibCalculator` court-circuite tout le pipeline via une boucle itérative `uint64` sans allocation intermédiaire (`calculateSmall`).

### 3.2 Noyau `internal/bigfft` (Hybride Fermat + NTT 3×64b `5-smooth` & `sci` `O(1)`)

Dérivé de `remyoudompheng/bigfft`, le paquet [`internal/bigfft/`](../FibCPU/docs/algorithms/BIGFFT.md) (**23 fichiers sources `.go`** de production) combine désormais deux régimes asymptotiques (`0 unsafe`, portable 32/64 bits) :

- **Régime 1 (`<= 192M` mots, `~F(17,7B)`) — FFT Schönhage-Strassen sur Fermat (`ADR-0016` D3)** : préserve `100 %` des gains `100K..10B` ; au-delà de **`1 152` mots** de résidu Fermat (`defaultFermatRecursiveFFTThreshold`), `fermat.Mul` et `fermat.Sqr` récursent directement par FFT négacyclique sur bump worker (`fourierSequential`, `0 alloc/op`), avec `fftSizeThreshold[15]` relevé à `900 << 20`.
- **Régime 2 (`> 192M` mots : `50B`, `100B`) — NTT 3×64 bits `5-smooth` 4-step *Strip-Mined L2-Fused* ([`ADR-0017`](../FibCPU/docs/adr/0017-hybrid-fermat-ntt-scale-100b.md) D1–D3)** : 9 nouveaux fichiers dans `bigfft` (`ntt_primes.go`, `ntt_kernels_ref.go`, `ntt_kernels_generic.go`, `ntt_4step.go`, `ntt_words_64.go`, `ntt_words_32.go`, `ntt_3p64.go` + 2 fichiers de tests dont `FuzzNTTMulSqr`, portant `bigfft` à `23` sources Go) plus `internal/fibonacci/ntt_integration_test.go`, utilisant $P_1 = 2^{64}-2^{32}+1$ (Goldilocks), $P_2 = 2^{64}-2^{40}+1$ (Solinas) et $P_3 = 2^{64}-241\cdot 2^{32}+1$ (Montgomery), longueurs `5-smooth` ($r_0 \in \{1, 3, 5, 15\}\cdot 2^k$) et reconstruction CRT Garner 192 bits parallèle en 2 passes en place. Transition mémoire propre (`DiscardBumpAllocator` + `PurgeLargeWordPools()` + `runtime.GC(); debug.FreeOSMemory()` + `releaseArenaBeforeGiantFinal`), libération précoce des opérandes `x`/`y` au Premier 3 + `debug.FreeOSMemory()` au-delà de `64M` mots, et deux modes finaux : **Direct** (défaut ou `--memory-limit >= 48G`) et **Compact** (Karatsuba 1 niveau demi-taille `N/2`, automatique si `0 < --memory-limit < 48 GiB`).
- **Recycleur 64 bits `largeWordPools` et allocateur bump (`ADR-0016` D1)** : 20 classes quart d'octave (`20M..512M` mots, écart `<= 25 %`, `New: nil` sans pré-chauffage, désactivé sur 32 bits) pilotées par le hint scopé `ReserveLargeWordCap(words) func()`, pools `nat`/`fermat` étendus jusqu'à `k = 18` en pointeurs (`0` boxing SA6002), `bumpAllocatorPools` en 4 paliers (`4K/64K/1M/16M`), découpage 3 indices `[lo:hi:hi]`, `EstimateTransformBumpCapacity` et `PolyFromIntPooled`.
- **Intégrité du cache FFT (`REV-14`, `ADR-0016` D5)** : `TransformCache` sépare les domaines `maphash` (`cacheKeyDomainNat = 0` vs `cacheKeyDomainPoly = 1`), encadre `p.M`, `len(p.A)` et chaque `uint64(len(a))` à `0 alloc/op`, plafonne `FFTCacheMaxBytesCap` à `512 MiB` et copie hors verrou `tc.mu.Lock()`.
- **Arithmétique neutre en architecture** : 6 primitives `math/big` (`addVV`, `subVV`, `addVW`, `subVW`, `shlVU`, `addMulVVW`) liées via `//go:linkname` + `//go:noescape` ([`arith_decl.go`](../FibCPU/internal/bigfft/arith_decl.go)), avec repli Go pur sous `-tags purego` ([`arith_purego.go`](../FibCPU/internal/bigfft/arith_purego.go), [`docs/PORTABILITY.md`](../FibCPU/docs/PORTABILITY.md)).
- **Notation scientifique `O(1)` (`internal/bigfft/scientific.go`, `ADR-0016` D4)** : `sciFloat{mant big.Float, exp int64}` normalisé dans `[0.5, 1)` + table `pow10Pow2Lo/Hi` 61 bits à arrondi dirigé, couvrant jusqu'à `bitLen < 7,66 × 10^18` (précision `P ∈ [1, 34]`, défaut `7`, arrondi IEEE *half-to-even*, report `9.999... → 1.000...e+(e+1)`, zéro `float64`, zéro conversion base 10).

### 3.3 Parallélisme hybride, arène `~2,66×`, `GCController` monotone et PGO

- **Parallélisme hybride P/E-cores (`ADR-0016` D3)** :
  1. *Inter-algorithmes* : `errgroup` sous `-algo all` (appel direct pour un seul calculateur).
  2. *Intra-algorithme (fenêtre outer-parallel)* : parallélisme borné à `max(runtime.GOMAXPROCS(0), 1)`, actif pour la FFT externe uniquement dans la fenêtre **`(1M, 4M]` bits** (`ParallelFFTThreshold = 1M`, `ParallelFFTMaxBits = 4M`, calibrée sur `1M..10B` pour éviter de dupliquer les tampons géants à `10B`).
  3. *Interne FFT* : `maxParallelFFTDepth = max(3, ceil(log2(GOMAXPROCS)))` (`5` sur 24 threads, garde `minDeepParallelWords = 4096`) avec **work-stealing atomique `parallelSteal`** équilibrant P-cores et E-cores.
- **Arène `~2,66×`, `detachedResult` et `GCController` monotone (`ADR-0016` D2)** :
  - `CalculationArena` dimensionne chaque slot intérieur à `w/2 + w/32 + 512` (`5` slots `≈ 2,66× F(n)` vs `10×` auparavant) et alloue la sortie finale (`i == 0`) hors arène avec transfert zéro-copie **`detachedResult`**.
  - `EstimateMemoryUsage(n)` applique désormais un modèle par morceaux (genou `nttBudgetKneeBytes = 868 MiB`, `~F(10,5B)`, [`ADR-0017`](../FibCPU/docs/adr/0017-hybrid-fermat-ntt-scale-100b.md) D4) : `0..10B` reste bit-identique à `ADR-0016` (`15,81 GiB` à `10B`, plafonds `512 MiB` cache / `768 MiB` pre-warm), et au-dessus la pente marginale est `3×` (**`26,10 GiB` à `50B`**, **`38,22 GiB` à `100B`**), garantissant la plage cohérente `[39G, 47G]` → Compact (`<= 31,4 Gio`) et `>= 48G` / défaut → Direct (`~40,4 Gio`).
  - `GCController` (`auto` par défaut pour $n \ge 10^6$, `aggressive`, `disabled`) est monotone (`gcAppliedLimit`), idempotent (`begun atomic.Bool`), lit `runtime/metrics` sans pause STW et atteint **`gc_cycles = 0`** jusqu'à `F(10B)`.
- **Cascade des seuils, calibration et PGO** ([`docs/CALIBRATION.md`](../FibCPU/docs/CALIBRATION.md), [`internal/config/thresholds.go`](../FibCPU/internal/config/thresholds.go)) :
  - Heuristiques par défaut : `DefaultParallelThreshold = 16 384` bits, `FFTThreshold = 220 000` bits (64 bits), `DefaultStrassenThreshold = 1 024` bits.
  - Calibration automatique `--auto-calibrate` à 3 paliers (profil JSON v5 `~/.fibcalc_calibration.json`, `FastStrategy`, `CompleteStrategy`) et profil PGO [`cmd/fibcalc/default.pgo`](../FibCPU/cmd/fibcalc/default.pgo) (`go build -trimpath -pgo=cmd/fibcalc/default.pgo`).

---

## 4. Vérification, exactitude et porte qualité

La stratégie de vérification ([`docs/TESTING.md`](../FibCPU/docs/TESTING.md)) couvre les **23 paquets** :

- **Oracle golden immuable** : [`internal/fibonacci/testdata/fibonacci_golden.json`](../FibCPU/internal/fibonacci/testdata/fibonacci_golden.json) contient **26 paires** jusqu'à $N = 200\,000$, générées par [`cmd/generate-golden`](../FibCPU/cmd/generate-golden/main.go) (`math/big` itératif, 0 import interne).
- **Tests *property-based* (`gopter`), fuzzing et E2E** : **`960`** `Test*` unitaires/d'intégration, `54` `Benchmark*`, 4 identités mathématiques (`Cassini`, récurrence, doublement, PGCD), **7 cibles `testing.F`** (`FuzzMul`, `FuzzSqr`, **`FuzzNTTMulSqr`**, `FuzzFastDoublingConsistency`, `FuzzFFTBasedConsistency`, `FuzzFibonacciIdentities`, `FuzzProgressMonotonicity`), tests `internal/fibc/fibc_test.go`, tests E2E boîte noire (`test/e2e/cli_e2e_test.go` et `extended_e2e_test.go` sur `bin`, `sci`, `list`, `range`, erreurs et codes de sortie), garde AST anti-`ReadMemStats` et liste blanche des **48 arêtes** ([`internal/arch_test.go`](../FibCPU/internal/arch_test.go)).
- **Couverture et portes qualité** : plancher bloquant à **90,0 %**. Dernières mesures vérifiées (`ADR-0017`, `2026-12-15`) : **93,4 %** Windows / **93,3 %** WSL2, `0` finding `golangci-lint v2.15.0` (défaut, `gmp` et `purego`), `0` `//nolint`/`//nosec`, `0` `unsafe`, `0` vulnérabilité `govulncheck v1.7.0` en WSL2, cross-builds `GOARCH=386` et `-tags purego` / `-tags gmp` verts, incluant `internal/fibonacci/ntt_integration_test.go`. [`scripts/check.sh`](../FibCPU/scripts/check.sh) et [`scripts/check.ps1`](../FibCPU/scripts/check.ps1) détectent automatiquement Go `>= 1.26`.
- **Gouvernance ADR** : **17 ADR** dans [`docs/adr/`](../FibCPU/docs/adr/) (`0001` à `0017`), culminant avec [`ADR-0015`](../FibCPU/docs/adr/0015-perf-audit-2026-12-decisions.md) (`v5.1.0`), [`ADR-0016`](../FibCPU/docs/adr/0016-audit-2026-12-08-scale-10b-decisions.md) (`10B`, parallélisme hybride et `REV-14`) et [`ADR-0017`](../FibCPU/docs/adr/0017-hybrid-fermat-ntt-scale-100b.md) (`50B`/`100B` hybride Fermat + NTT 3×64 bits `5-smooth` et I/O `"FIBC"` v1 `256 KiB`).
- **Validation transversale (`tests/`) & pilotage Cockpit** : les 4 cibles `fibcpu:{fast,matrix,fft,all}` sont certifiées en parité SHA-256 `"FIBC"` v1 et `sci` `O(1)` contre `FibPolyglotte`, `FibGPU` et `FibCPUGPU` jusqu'à `10B` (`tests/`) et en parité cryptographique **64/64 exacte** contre `FibCPUGPU` CUDA sur **`1B`, `10B`, `50B` et `100B`** (`0 CU`), et pilotables visuellement dans [Web Cockpit](../cockpit/README.md) (`StudioView`, `FibCpuExpertView`, calibration v5 et profils PGO).

---

## 5. Mesures vérifiées dans le dépôt

### 5.1 Mise à l'échelle `100M..100B` sur station 24 threads (`ADR-0017`, `2026-12-15`)

**Conditions (`ADR-0017`, `2026-12-15`)** : Intel Core Ultra 9 275HX (24C/24T, 63,38 Gio DDR5), WSL2 `52G` RAM `go1.26.1` et Windows 11 natif `go1.27.5` (post-`wsl --shutdown`), séquentiel sans contention, `0 CU`, `0` swap. Source : [`ADR-0017`](../FibCPU/docs/adr/0017-hybrid-fermat-ntt-scale-100b.md) et [`docs/PERFORMANCE.md`](../FibCPU/docs/PERFORMANCE.md).

| $N$ | `bitlen` | Mode | WSL2 `calc` / `wall` (`VmHWM`) | Windows `calc` / `wall` (`PeakWS`) | `SHA-256[:12]` (`FibCPU` ≡ `FibCPUGPU` 64/64) |
|---:|---:|---|---|---|---|
| `100M` | `69 424 191` | Fermat (`gc=0`) | `81 ms` / `0,11 s` (`0,11 Gio`) | `69 ms` / `111 ms` (`0,14 Gio`) | `db66424f296e` |
| `1B` | `694 241 913` | Fermat (`gc=0`) | `836 ms` / `0,89 s` (`bin 939 ms`, `1,22 Gio`) | `718 ms` / `771 ms` (`1,24 Gio`) | `c084099bdc04` |
| `10B` | `6 942 419 136` | Fermat (`gc=0`) | **`8,781 s`** / `8,96 s` (`bin 9,97 s`, `10,51 Gio`) | **`8,130 s`** / `8,46 s` (`9,81 Gio`) | `725499faec5b` |
| `50B` | `34 712 095 681` | NTT Direct / Compact `36G` | **`59,572 s`** / **`58,36 s`** (`23,27 Gio`) · Compact `1m 15,36 s` (`15,77 Gio`) | `1m 02,65 s` / `62,78 s` (`20,22 Gio`) | `684aaf382834` |
| **`100B`** | `69 424 191 362` | **NTT Direct** | `2m 00,55 s` / **`1m 59,78 s`** (`40,39 Gio`, `2129 %` CPU) | **`2m 13,40 s`** / `133,69 s` (`40,41 Gio`) | **`a958718e6c54`** |
| **`100B`** | `69 424 191 362` | **NTT Compact (`44G` / `40G`)** | `2m 40,42 s` / **`2m 35,72 s`** (**`28,32 Gio <= 32 Gio`**) · `40G` : `2m 34,89 s` (`31,37 Gio`) | — | **`a958718e6c54`** |

- Avant `ADR-0017`, `10B` en flux `"FIBC"` v1 prenait `13,56 s` (`10,66 s` calc WSL2 / `8,80 s` Win, `ADR-0016`) et `50B`/`100B` étaient impossibles sur Fermat pur (OOM `> 128 Gio`). Sur `benchstat` (`a3e9b13 → 5b93e9a`, `ADR-0016`), la baseline `100K..10M` avait déjà gagné `−15,78 %` en `sec/op` et `−43,01 %` en `allocs/op`.

### 5.2 Repère historique 2 vCPUs (`v5.1.0`, `2026-12-04`, autre hôte)

**Conditions** : `go1.26.1 linux/amd64`, Intel Xeon 2,30 GHz, `GOMAXPROCS=2`, `libgmp 6.3.0`. Sources : [`docs/PERFORMANCE.md`](../FibCPU/docs/PERFORMANCE.md), [`docs/audits/bench-baseline.txt`](../FibCPU/docs/audits/bench-baseline.txt) et [`docs/audits/INDEX.md`](../FibCPU/docs/audits/INDEX.md).

| $N$ | `FastDoubling` (Go pur, 2 vCPUs) | `GMPCalculator` (`-tags gmp`) | `FFTBased` |
|---:|---|---|---|
| `1 000 000` | `5,885 ms` (`113,1 Kio`) | `3,730 ms` (ratio `1,61×`) | `7,540 ms` |
| `10 000 000` | `58,99 ms` (`1 010,2 Kio`) | `53,43 ms` (ratio **`1,13×`**) | `60,57 ms` |
| `100 000 000` | `881,2 ms` (`425,2 Mio`) | — | **`825,7 ms`** (`418,1 Mio`) |

*(Note : les relevés `2026-12-04` sur 2 vCPUs et `2026-12-08/09` sur station 24 threads changent d'hôte, de nombre de cœurs et de code et ne sont pas directement comparables.)*

---

## 6. Forces, limites et compromis architecturaux

### Forces

- **Performance Go pur (`0 unsafe`) jusqu'à `F(100B)` sans GPU** : `10B` en **`8,13 s`** Win / `8,78 s` WSL2 (`gc=0`, `bin 9,97 s`), `50B` en `58,36 s` WSL2 (`23,27 Gio`) et **`100B` en `1m 59,78 s` Direct (`40,39 Gio`) / `2m 35,72 s` Compact (`28,32 Gio <= 32 Gio`)**, certifiés `SHA-256` 64/64 contre `FibCPUGPU` CUDA.
- **Architecture verrouillée mécaniquement** : les **23 paquets / 48 arêtes** exactes d'`internal/arch_test.go`, les feuilles pures (`bigfft`, `fibc`, `fibmath`) et le décorateur `FibCalculator` garantissent une isolation pérenne du domaine.
- **Convergence `"FIBC"` v1 et observabilité complète** : sortie binaire streaming (`256 KiB` déroulé `4×`, `0 unsafe`) compatible bit-à-bit avec `FibPolyglotte`, `FibGPU` et `FibCPUGPU`, notation scientifique `O(1)` jusqu'à `bitLen < 7,66 × 10^18`, `-list`/`-range`, `-algo all` (code `3`), TUI non-STW et garde `--memory-limit` pilotant automatiquement Direct vs Compact.
- **Rigueur expérimentale** : **17 ADR**, artefacts `benchstat` ABBA et contre-vérification `FibCPUGPU` / `FibGPU` + `tests/`.

### Limites et compromis

- **Écart CPU pur face au GPU CUDA sur `1B..100B`** : bien que `FibCPU` certifie désormais `100B` en Go pur sous `2 minutes`, il reste `~6,4×` plus lent que `FibCPUGPU` CUDA sur RTX 5080 (`18,78 s` JSON wall WSL2 / `18,55 s` Win) et consomme `~40,4 Gio` en Direct (`28,32 Gio` en Compact `-memory-limit 44G`). `ValidateMemoryBudget` rejette tout `N` dépassant `2^48` octets (code `4`).
- **Dépendance par défaut à `go:linkname`** : `internal/bigfft/arith_decl.go` appelle 6 routines internes non exportées de `math/big`, mitigée par le repli `-tags purego` (`arith_purego.go`).
- **Variantes et CI monorepo** : `-tags gmp` exige CGO + `libgmp-dev` (absent de Windows natif sans MinGW/WSL) ; `govulncheck` natif Windows subit sur cet hôte une erreur TLS CA compensée par WSL2 ; les cibles 32 bits compilent mais restent hors CI ; [`FibCPU/.github/workflows/ci.yml`](../FibCPU/.github/workflows/ci.yml) ne s'exécute pas automatiquement dans `agbruneau/Fibonacci`.
- **Compromis d'ingénierie assumés** : annulation à gros grain entre pas de doublement ([`ADR-0006`](../FibCPU/docs/adr/0006-fft-recursion-cancellation.md)), hausse locale de `B/op` à `10M` dans la fenêtre outer-parallel `(1M, 4M]` compensée par `−12,6 %` de latence et `−66,4 %` d'allocations à `100M` ([`ADR-0016`](../FibCPU/docs/adr/0016-audit-2026-12-08-scale-10b-decisions.md)), et rétention temporaire des pools en mode `auto` (`--gc-control aggressive` disponible).

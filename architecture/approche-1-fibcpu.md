# Approche 1 — FibCalc (`FibCPU/`)

> **Dossier d'architecture globale (SAD)** · [SAD global](README.md) · **Approche 1 — FibCPU (ici)** · [Approche 2 — FibPolyglotte](approche-2-fibpolyglotte.md) · [Approche 3 — FibGPU](approche-3-fibgpu.md) · [Approche 4 — FibCPUGPU](approche-4-fibcpugpu.md) · [Analyse comparative et décision](analyse-comparative-et-decision.md) · [Présentation HTML](presentation.html) · [Atlas interactif](atlas/index.html)
>
> **Monorepo `agbruneau/Fibonacci`** · Module Go `github.com/agbruneau/Fibonacci/FibCPU` · État vérifié : **`ADR-0016` + convergence `"FIBC"` v1 (`100 %` binaire)** · Licence Apache 2.0 (cœur `bigfft` sous BSD-3-Clause, voir [`FibCPU/NOTICE`](../FibCPU/NOTICE)).

---

## 1. Rôle et philosophie architecturale

[`FibCPU/`](../FibCPU/README.md) (binaire `fibcalc`, issu du dépôt d'origine `agbruneau/FiboGo`) est le volet **calculateur CPU haute performance en Go pur** du monorepo. Il utilise le calcul exact de $F(n)$ comme banc d'essai pour combiner trois disciplines dans un même dépôt :

- **Algorithmique asymptotique 100 % binaire** : comparer plusieurs familles d'algorithmes en $O(\log n)$ opérations sur grands entiers (`fast`, `matrix`, `fft`, plus `gmp` optionnel), avec sortie binaire canonique `"FIBC"` v1 (`-format bin`), notation scientifique `O(1)` (`-format sci`, `-precision 1..34`) et listes/plages en streaming (`-list`, `-range`). Toute sortie décimale base 10 et `-last-digits` ont été supprimés pour aligner le module sur le contrat binaire du monorepo.
- **Ingénierie de performance Go jusqu'à `10B`** : minimiser les allocations, la pression sur le garbage collector et la contention CPU sur architecture hybride P/E-cores (arène contiguë `~2,66×` + `detachedResult`, recycleur 64 bits `largeWordPools`, allocateur bump scopé, `GCController` monotone sans pause STW, work-stealing `parallelSteal`, auto-calibration et PGO).
- **Méthode logicielle stricte** : Clean Architecture à dépendances unidirectionnelles gardées mécaniquement par test (**23 paquets, 48 arêtes**), registre formel de **16 ADR** ([`docs/adr/`](../FibCPU/docs/adr/)), porte qualité locale bloquante et discipline probante où chaque gain chiffré repose sur un artefact `benchstat` ABBA daté ([`docs/audits/INDEX.md`](../FibCPU/docs/audits/INDEX.md)).

Le module cible **Go 1.26.1+** ([`go.mod`](../FibCPU/go.mod), sans directive `toolchain`) et s'exécute comme un binaire autonome sans service externe, ni réseau, ni base de données : seules les interfaces OS (signaux, compteurs CPU/mémoire), le système de fichiers (profil de calibration JSON, export `-o`, profils `pprof`) et, en option, `libgmp` via `-tags gmp` franchissent sa frontière ([`docs/architecture/system-context.md`](../FibCPU/docs/architecture/system-context.md)).

---

## 2. Architecture logicielle et couches

### 2.1 Découpage en couches et invariants vérifiés

Le module compte **23 paquets Go** (`21` de production, `132` fichiers `.go` de production pour **`24 047` LOC** et `140` fichiers de test pour **`37 228` LOC**, incluant `internal/fibc`) reliés par **48 arêtes d'import internes directes** exactes ([`internal/arch_test.go`](../FibCPU/internal/arch_test.go), [`docs/architecture/dependency-graph.md`](../FibCPU/docs/architecture/dependency-graph.md)).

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
        Mem["internal/fibonacci/memory (arène ~2,66x, GCController, budget)"]
        FMath["internal/fibonacci/fibmath (GrowthFactor, BitsFor, 93)"]
        FFT["internal/bigfft (Schönhage-Strassen récursif, sci O(1), largeWordPools)"]
    end

    subgraph Feuilles["Paquets feuilles transverses"]
        FIBC["internal/fibc (codec FIBC v1 streaming, 0 import interne)"]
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
| Domaine | `internal/fibonacci`, `internal/fibonacci/memory`, `internal/fibonacci/fibmath`, `internal/bigfft` | Algorithmes, frameworks de boucle, stratégies, fabrique `DefaultFactory`, gestion mémoire/GC, moteur FFT Schönhage-Strassen, `largeWordPools` et formateur scientifique `O(1)` (`scientific.go`). |
| Présentation | `internal/cli`, `internal/cli/completion`, `internal/tui` | Rendu terminal (`-format none\|bin\|sci`, `-precision 1..34`, `-list`, `-range`, export atomique `-o`), générateurs de complétion shell, tableau de bord TUI Bubble Tea. |
| Feuilles | `internal/fibc`, `internal/apperrors`, `internal/progress`, `internal/clock`, `internal/format`, `internal/metrics`, `internal/ui`, `internal/testutil`, `internal` | Codec binaire `"FIBC"` v1 en streaming (`StreamWriter`/`ReadFrame`/`ReadBigInt`) ; erreurs typées et codes de sortie ; observer de progression ; horloge haute résolution ; formatage ; indicateurs zéro-alloc ; thèmes (`NO_COLOR`) ; utilitaires de test ; sentinelle d'architecture. |

### 2.3 Contrat CLI, format `"FIBC"` v1, TUI et codes de sortie

- **Contrat CLI binaire (`cmd/fibcalc`, `internal/config`, `internal/cli`)** :
  - Aucun argument positionnel accepté (`fibcalc 100` quitte avec code `4`). Priorité : flags CLI > variables `FIBCALC_*` > profil de calibration v5 > heuristiques matérielles > valeurs par défaut.
  - Calcul d'un terme (`-n <uint64>`, défaut `100000000`), plage contiguë (`-range A..B`) ou liste (`-list N`, `-list A..B`, `-list n1,n2,...`, mutuellement exclusif avec `-range`).
  - Formats : `-format none|bin|sci` (défaut `none`), `-precision 1..34` (défaut `7` pour `sci`). Sans `-o`, `-format bin` et `-format sci` écrivent directement le flux brut sur `stdout` sans bannière ; avec `-q`, un calcul unique sans `-format` explicite émet `sci` ; en mode liste, `-o` sans `-format` explicite écrit en `bin` (`"FIBC"` v1).
  - Les anciens chemins décimaux base 10 (`FormatDecimalFast`, `-last-digits K`, relais `internal/fibonacci/decimal.go` et `internal/orchestration/decimal.go`) ont été supprimés.
- **Codec `"FIBC"` v1 (`internal/fibc`)** : en-tête canonique 24 octets LE (`"FIBC"`, `version = 1`, `n`, `bitlen` avec `bitlen == 0` ssi `n == 0`) suivi de `L = 0` ou `(bitlen - 1)/64 + 1` limbes `uint64_le` (LSW-first, limbe de tête non nul, contrôle de débordement `24 + 8*L`, rejet d'octets parasites dans `ReadBigInt`). Les listes et plages en streaming sont une concaténation directe de trames auto-cadrées (`StreamWriter` / `ReadFrame`).
- **Interfaces orientées consommateur** ([`docs/architecture/patterns/interface-hierarchy.md`](../FibCPU/docs/architecture/patterns/interface-hierarchy.md)) : `orchestration.CalculatorSource`, `app.CalculatorRegistry`, `ProgressReporter`, `ResultPresenter`, `ErrorHandler`, `fibonacci.Calculator` / `CoreCalculator` (décorateur `FibCalculator` avec chemin rapide $n \le 93$), `Multiplier` / `DoublingStepExecutor` et `calibration.Reporter`.
- **TUI et journalisation** : en mode `-tui`, `internal/tui` applique le cycle Elm de Bubble Tea, échantillonne `runtime/metrics` toutes les 500 ms sans pause STW (garanti par garde AST anti-`ReadMemStats`) et mesure l'hôte via `gopsutil/v4`. `--log-level` (`off|error|warn|info|debug`) injecte un `*slog.Logger` sur `stderr`.
- **Erreurs typées et codes de sortie POSIX** ([`internal/apperrors/errors.go`](../FibCPU/internal/apperrors/errors.go)) : `0` (`ExitSuccess`), `1` (`ExitErrorGeneric`), `2` (`ExitErrorTimeout`, `context.DeadlineExceeded`), `3` (`ExitErrorMismatch`, divergence `-algo all`), `4` (`ExitErrorConfig`, flags, positionnel, budget mémoire ou `N` non adressable `> 2^48`), `130` (`ExitErrorCanceled`, `SIGINT`/`SIGTERM`).

---

## 3. Algorithmes et optimisations

### 3.1 Calculateurs

| Mode (`-algo`) | Algorithme vérifié | Particularités `ADR-0015` / `ADR-0016` |
|---|---|---|
| `fast` | **Fast Doubling de Takahashi** (`DoublingFramework` + `AdaptiveStrategy`) | Préfixe MSB pur `uint64` (`advanceUint64Prefix`), **2 carrés par bit intérieur** sur $(F(k), F(k-1))$, **1 produit au bit final** `i == 0` quelle que soit la parité ([`ADR-0015`](../FibCPU/docs/adr/0015-perf-audit-2026-12-decisions.md) D2). Bascule vers `bigfft` dès `FK.BitLen() > FFTThreshold` (`220 000` bits → $n = 633\,790$). |
| `matrix` | **Exponentiation matricielle** $Q^{n-1}$ (`MatrixFramework`, LSB → MSB) | Spécialisation $Q^{2^i}$ en **3 produits (`isFibSymMatrix`) et 2 carrés (`knownFibDet`)** (`−35,7 %` sur `MatrixExp/10M` dans [`ADR-0016`](../FibCPU/docs/adr/0016-audit-2026-12-08-scale-10b-decisions.md)), tout en préservant Strassen-Winograd (6 produits) et 4 produits pour les matrices arbitraires ; `localFFTCache` et tableaux de tâches à 0 échappement tas. |
| `fft` | **FFT-Based Doubling** (`DoublingFramework` + `FFTOnlyStrategy`) | Même boucle Takahashi que `fast`, FFT forcée à chaque étape ; partage `stateCache`, `largeWordPools` et le parallélisme de `fast`. |
| `gmp` (`-tags gmp`) | **Takahashi sur GNU MP** (`internal/fibonacci/calculator_gmp.go`, `github.com/ncw/gmp`) | Boucle autonome à 2 carrés + 1 produit final sur `*gmp.Int` avec préfixe `uint64` et rotation de pointeurs (zéro copie `.Set()`), préservant annulation et progression. Auto-enregistré via `init()` dans `taggedRegistrations`. |
| `all` *(défaut)* | **Validation croisée parallèle** | Lance tous les calculateurs enregistrés en parallèle via `errgroup` et compare les résultats par `big.Int.Cmp` (code `3` sur discordance). |

Pour $n \le 93$ (`fibmath.MaxUint64Index`), `FibCalculator` court-circuite tout le pipeline via une boucle itérative `uint64` sans allocation intermédiaire (`calculateSmall`).

### 3.2 Noyau `internal/bigfft` (FFT Schönhage-Strassen récursive & `sci` `O(1)`)

Dérivé de `remyoudompheng/bigfft`, le paquet [`internal/bigfft/`](../FibCPU/docs/algorithms/BIGFFT.md) effectue la multiplication et la mise au carré modulo $2^k + 1$ dans l'anneau de Fermat :

- **Complexité $O(n \log n \log \log n)$ et récursion négacyclique `ADR-0016`** : au-delà de **`1 152` mots** de résidu Fermat (`defaultFermatRecursiveFFTThreshold`, abaissé depuis `1 800` dans [`ADR-0016`](../FibCPU/docs/adr/0016-audit-2026-12-08-scale-10b-decisions.md) D3), `fermat.Mul` et `fermat.Sqr` récursent directement par FFT négacyclique sur bump worker (`fourierSequential`, `0 alloc/op`, `0` contention sémaphore), avec `fftSizeThreshold[15]` relevé à `900 << 20`.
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
  - `EstimateMemoryUsage(n)` plafonne les sous-systèmes bornés (`cacheMaxBytes = 512 MiB`, `overheadPoolWarmMaxBytes = 768 MiB`) → **`15,8 Go` estimés à `10B`** (vs `145,5 Go` auparavant), supprimant tout besoin de `GOMEMLIMIT` manuel jusqu'à `F(10B)`.
  - `GCController` (`auto` par défaut pour $n \ge 10^6$, `aggressive`, `disabled`) est monotone (`gcAppliedLimit`), idempotent (`begun atomic.Bool`), lit `runtime/metrics` sans pause STW et atteint **`gc_cycles = 0`** jusqu'à `F(10B)`.
- **Cascade des seuils, calibration et PGO** ([`docs/CALIBRATION.md`](../FibCPU/docs/CALIBRATION.md), [`internal/config/thresholds.go`](../FibCPU/internal/config/thresholds.go)) :
  - Heuristiques par défaut : `DefaultParallelThreshold = 16 384` bits, `FFTThreshold = 220 000` bits (64 bits), `DefaultStrassenThreshold = 1 024` bits.
  - Calibration automatique `--auto-calibrate` à 3 paliers (profil JSON v5 `~/.fibcalc_calibration.json`, `FastStrategy`, `CompleteStrategy`) et profil PGO [`cmd/fibcalc/default.pgo`](../FibCPU/cmd/fibcalc/default.pgo) (`go build -trimpath -pgo=cmd/fibcalc/default.pgo`).

---

## 4. Vérification, exactitude et porte qualité

La stratégie de vérification ([`docs/TESTING.md`](../FibCPU/docs/TESTING.md)) couvre les **23 paquets** :

- **Oracle golden immuable** : [`internal/fibonacci/testdata/fibonacci_golden.json`](../FibCPU/internal/fibonacci/testdata/fibonacci_golden.json) contient **26 paires** jusqu'à $N = 200\,000$, générées par [`cmd/generate-golden`](../FibCPU/cmd/generate-golden/main.go) (`math/big` itératif, 0 import interne).
- **Tests *property-based* (`gopter`), fuzzing et E2E** : `943` tests unitaires/d'intégration, `54` benchmarks, 4 identités mathématiques (`Cassini`, récurrence, doublement, PGCD), **6 cibles `testing.F`** (`FuzzMul`, `FuzzSqr`, `FuzzFastDoublingConsistency`, `FuzzFFTBasedConsistency`, `FuzzFibonacciIdentities`, `FuzzProgressMonotonicity` — la 7e cible décimale ayant été retirée avec la base 10), tests `internal/fibc/fibc_test.go`, tests E2E boîte noire (`test/e2e/cli_e2e_test.go` et `extended_e2e_test.go` sur `bin`, `sci`, `list`, `range`, erreurs et codes de sortie), garde AST anti-`ReadMemStats` et liste blanche des **48 arêtes** ([`internal/arch_test.go`](../FibCPU/internal/arch_test.go)).
- **Couverture et portes qualité** : plancher bloquant à **90,0 %**. Dernières mesures vérifiées (`ADR-0016`) : **93,1 %** WSL2 / **93,3 %** Windows, `0` finding `golangci-lint v2.15.0` (défaut, `gmp` et `purego`), `0` vulnérabilité `govulncheck v1.7.0` en WSL2, cross-builds `386`/`arm`/`arm64` et `-tags purego` verts. [`scripts/check.sh`](../FibCPU/scripts/check.sh) et [`scripts/check.ps1`](../FibCPU/scripts/check.ps1) détectent automatiquement Go `>= 1.26`.
- **Gouvernance ADR** : **16 ADR** dans [`docs/adr/`](../FibCPU/docs/adr/) (`0001` à `0016`), culminant avec [`ADR-0015`](../FibCPU/docs/adr/0015-perf-audit-2026-12-decisions.md) (`v5.1.0`) et [`ADR-0016`](../FibCPU/docs/adr/0016-audit-2026-12-08-scale-10b-decisions.md) (`10B`, parallélisme hybride et `REV-14`).
- **Validation transversale (`tests/`) & pilotage Cockpit** : les 4 cibles `fibcpu:{fast,matrix,fft,all}` sont certifiées en parité SHA-256 `"FIBC"` v1 et `sci` `O(1)` contre `FibPolyglotte` et `FibGPU` jusqu'à `10B` via [`scripts/test-consolidated.ps1`](../scripts/test-consolidated.ps1) (`0 CU`), et pilotables visuellement dans [Web Cockpit](../cockpit/README.md) (`StudioView`, `FibCpuExpertView`, calibration v5 et profils PGO).

---

## 5. Mesures vérifiées dans le dépôt

### 5.1 Mise à l'échelle `1M..10B` sur station 24 threads (`ADR-0016` & suite consolidée)

**Conditions (`ADR-0016`, `2026-12-08`, `5b93e9a`)** : Intel Core Ultra 9 275HX (24 threads, 8 P-cores + 16 E-cores, 64 Gio RAM), `go1.27.4`, binaire PGO sans `GOMEMLIMIT` manuel. Source : [`ADR-0016`](../FibCPU/docs/adr/0016-audit-2026-12-08-scale-10b-decisions.md) et [`docs/PERFORMANCE.md`](../FibCPU/docs/PERFORMANCE.md).

| $N$ | `bitlen` | `win-fast` PGO (`ADR-0016`) | `wsl-fast` PGO (`ADR-0016`) | Suite consolidée Win (`-format bin -q`, flux FIBC v1) | Empreinte `SHA-256[:12]` vérifiée |
|---:|---:|---|---|---|---|
| `1 000 000` | `694 241` | `2,60 ms` (~11 Mio RSS) | — | **`14,4 ms`** (`fft` `14,0`, `matrix` `16,2`, `all` `16,9`) | `465629b3b1ae` |
| `10 000 000` | `6 942 418` | `13,31 ms` (~28 Mio RSS) | — | **`27,7 ms`** (`fft` `29,1`, `all` `51,6`, `matrix` `55,7`) | `eecaad085086` |
| `100 000 000` | `69 424 191` | **`72,39 ms`** (~160 Mio RSS) | `86,04 ms` (`−32,4 %`) | **`135,5 ms`** (`fft` `140,7 ms`) | `db66424f296e` |
| `1 000 000 000` | `694 241 913` | **`789,80 ms`** (~1,54 Gio RSS) | `885,88 ms` (`−38,7 %`) | **`1 276,6 ms`** (streaming `"FIBC"` v1 ~87 Mo) | `c084099bdc04` |
| `10 000 000 000` | `6 942 419 136` | **`8,795 s`** (`10,90 GiB`, `gc=0`) | `10,662 s` (`10,63 GiB`, `gc=0`) | **`13 557,6 ms`** (streaming `"FIBC"` v1 ~868 Mo) | `725499faec5b` |

- Sur cette station 24 threads, `win-fast` PGO à `10B` (`8,80 s`) se place à **`1,34×`** de `cpu-flint (T=8)` et **`4,18×` plus rapide** que `wsl-gmp` (mono-thread).
- Sur `benchstat` (`a3e9b13 → 5b93e9a`, WSL2 24 threads), `ADR-0016` réduit la moyenne géométrique de **`−15,78 %` en `sec/op`** et **`−43,01 %` en `allocs/op`** ; le profil `pprof 100M` passe de `111,67 → 79,55 ms/op` (`−28,8 %`, parallélisme `525,4 % → 802,5 %`).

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

- **Performance Go pur jusqu'à `F(10B)`** : `8,80 s` en calcul pur (`13,56 s` en flux binaire `"FIBC"` v1 de `~868 Mo`) sur station 24 threads sans `GOMEMLIMIT` manuel ni cycle GC (`gc=0`), à `1,13×` de `libgmp` à `10M` sur 2 vCPUs et `4,18×` devant `gmp` mono-thread à `10B`.
- **Architecture verrouillée mécaniquement** : les **23 paquets / 48 arêtes** exactes d'`internal/arch_test.go`, les feuilles pures (`bigfft`, `fibc`, `fibmath`) et le décorateur `FibCalculator` garantissent une isolation pérenne du domaine.
- **Convergence `"FIBC"` v1 et observabilité complète** : sortie binaire streaming compatible bit-à-bit avec `FibPolyglotte` et `FibGPU`, notation scientifique `O(1)` jusqu'à `bitLen < 7,66 × 10^18`, `-list`/`-range`, `-algo all` (code `3`), TUI non-STW et garde `--memory-limit`.
- **Rigueur expérimentale** : **16 ADR**, artefacts `benchstat` ABBA et contre-vérification `FibGPU` + `tests/`.

### Limites et compromis

- **Plafond CPU/RAM d'un nœud unique** : `F(10B)` consomme `~10,9 GiB` de RAM (estimation de sécurité `15,8 Go`) et reste `~9,5×` plus lent en wall-to-wall que `FibGPU cuda-ntt` (`1,43 s` sur RTX 5080, `141 MiB` RAM hôte). `ValidateMemoryBudget` rejette tout `N` dépassant `2^48` octets (code `4`).
- **Dépendance par défaut à `go:linkname`** : `internal/bigfft/arith_decl.go` appelle 6 routines internes non exportées de `math/big`, mitigée par le repli `-tags purego` (`arith_purego.go`).
- **Variantes et CI monorepo** : `-tags gmp` exige CGO + `libgmp-dev` (absent de Windows natif sans MinGW/WSL) ; `govulncheck` natif Windows subit sur cet hôte une erreur TLS CA compensée par WSL2 ; les cibles 32 bits compilent mais restent hors CI ; [`FibCPU/.github/workflows/ci.yml`](../FibCPU/.github/workflows/ci.yml) ne s'exécute pas automatiquement dans `agbruneau/Fibonacci`.
- **Compromis d'ingénierie assumés** : annulation à gros grain entre pas de doublement ([`ADR-0006`](../FibCPU/docs/adr/0006-fft-recursion-cancellation.md)), hausse locale de `B/op` à `10M` dans la fenêtre outer-parallel `(1M, 4M]` compensée par `−12,6 %` de latence et `−66,4 %` d'allocations à `100M` ([`ADR-0016`](../FibCPU/docs/adr/0016-audit-2026-12-08-scale-10b-decisions.md)), et rétention temporaire des pools en mode `auto` (`--gc-control aggressive` disponible).

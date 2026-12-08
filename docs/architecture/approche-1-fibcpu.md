# Approche 1 — FibCalc (`FibCPU/`)

> **Dossier d'architecture globale (SAD)** · [SAD global](README.md) · **Approche 1 — FibCPU (ici)** · [Approche 2 — FibPolyglotte](approche-2-fibpolyglotte.md) · [Approche 3 — FibGPU](approche-3-fibgpu.md) · [Analyse comparative et décision](analyse-comparative-et-decision.md) · [Présentation HTML](presentation.html)
>
> **Monorepo `agbruneau/Fibonacci`** · Module Go `github.com/agbruneau/Fibonacci/FibCPU` · Version vérifiée : **`v5.1.0`** (`2026-12-04`) · Licence Apache 2.0 (cœur `bigfft` sous BSD-3-Clause, voir [`FibCPU/NOTICE`](../../FibCPU/NOTICE)).

---

## 1. Rôle et philosophie architecturale

[`FibCPU/`](../../FibCPU/README.md) (binaire `fibcalc`, issu du dépôt d'origine `agbruneau/FiboGo`) est le volet **calculateur CPU haute performance en Go pur** du monorepo. Il utilise le calcul exact de $F(n)$ comme banc d'essai pour combiner trois disciplines dans un même dépôt :

- **Algorithmique asymptotique** : comparer plusieurs familles d'algorithmes en $O(\log n)$ opérations sur grands entiers (`fast`, `matrix`, `fft`, plus `gmp` optionnel) et un mode modulaire `-last-digits K` en mémoire $O(K)$.
- **Ingénierie de performance Go** : minimiser les allocations, la pression sur le garbage collector et la contention CPU (arène contiguë, pools par classes de taille, allocateur bump $O(1)$, contrôle du GC sans pause STW, parallélisme adaptatif, auto-calibration et PGO).
- **Méthode logicielle stricte** : Clean Architecture à dépendances unidirectionnelles gardées mécaniquement par test, registre formel de 15 ADR ([`docs/adr/`](../../FibCPU/docs/adr/)), porte qualité locale bloquante et discipline probante où chaque gain chiffré repose sur un artefact `benchstat` ABBA daté ([`docs/audits/HISTORY.md`](../../FibCPU/docs/audits/HISTORY.md)).

Le module cible **Go 1.26.1+** ([`go.mod`](../../FibCPU/go.mod), sans directive `toolchain`) et s'exécute comme un binaire autonome sans service externe, ni réseau, ni base de données : seules les interfaces OS (signaux, compteurs CPU/mémoire), le système de fichiers (profil de calibration JSON, export `-o`, profils `pprof`) et, en option, `libgmp` via `-tags gmp` franchissent sa frontière ([`docs/architecture/system-context.md`](../../FibCPU/docs/architecture/system-context.md)).

---

## 2. Architecture logicielle et couches

### 2.1 Découpage en couches et invariants vérifiés

Le module compte **22 paquets Go** (`21 532` LOC de production et `35 921` LOC de tests d'après `make stats` dans [`FibCPU/README.md`](../../FibCPU/README.md)) reliés par **47 arêtes d'import internes directes** exactes ([`docs/architecture/dependency-graph.md`](../../FibCPU/docs/architecture/dependency-graph.md)).

La chaîne principale suit l'ordre strict :

`cmd/fibcalc` → `internal/app` → `internal/orchestration` → `internal/fibonacci` → `internal/bigfft`

Deux invariants structurants encadrent ce graphe :

1. **Isolation du domaine et du noyau** : `internal/bigfft` et `internal/fibonacci/fibmath` n'importent aucun paquet interne. `internal/cli` et `internal/tui` n'importent jamais `internal/fibonacci` : les types `Calculator` et `Options`, ainsi que les fonctions `FormatDecimal` et `DecimalMetadata`, leur parviennent par les alias et relais d'`internal/orchestration` ([`ADR-0015`](../../FibCPU/docs/adr/0015-perf-audit-2026-12-decisions.md) D3). `internal/config` est un frère d'`orchestration` (n'importe ni la racine `fibonacci` ni `bigfft`).
2. **Liste blanche exhaustive exécutée par `go test`** : [`internal/arch_test.go`](../../FibCPU/internal/arch_test.go) (`TestArchitectureLayering`, [`ADR-0014`](../../FibCPU/docs/adr/0014-suivi-2026-10-decisions.md) D4) interroge `go list` sur tous les paquets de production et échoue si une arête manque à `allowedImports`, si une arête listée n'existe plus ou si un nouveau paquet n'est pas classifié. Il s'agit d'une garde de **test** (le paquet `internal` ne contient aucun fichier hors `*_test.go`).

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
        CLI["internal/cli (spinner, sortie, export -o)"]
        Comp["internal/cli/completion (bash, zsh, fish, powershell)"]
        TUI["internal/tui (Bubble Tea Elm, runtime/metrics)"]
    end

    subgraph UseCase["Couche Orchestration"]
        Orch["internal/orchestration (errgroup, agrégation, comparaison)"]
    end

    subgraph Domain["Couche Domaine et Noyau"]
        Fib["internal/fibonacci (Takahashi, Matrix, FFT, GMP, modulaire)"]
        Mem["internal/fibonacci/memory (arène 2x, GCController, budget)"]
        FMath["internal/fibonacci/fibmath (GrowthFactor, BitsFor, 93)"]
        FFT["internal/bigfft (Schönhage-Strassen récursif, 0 import interne)"]
    end

    subgraph Feuilles["Paquets feuilles transverses"]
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

### 2.2 Inventaire des paquets

| Couche | Paquets | Responsabilité vérifiée |
|---|---|---|
| Entrée & outillage | `cmd/fibcalc`, `cmd/generate-golden`, `test/e2e` | Binaire principal (`run()` testable + codes POSIX) ; générateur golden autonome (`math/big` itératif, 0 import interne) ; tests boîte noire du binaire. |
| Application | `internal/app`, `internal/config`, `internal/calibration` | Racine de composition (`Application`, `AppOption`/`WithFactory`), dispatch des modes (`completion` → `calibrate` → `auto-calibrate` → `tui` → `calculate`), cascade de configuration et calibration v5. |
| Orchestration | `internal/orchestration` | Sélection des calculateurs, exécution directe (1 calculateur) ou `errgroup` (`-algo all`), comparaison `big.Int.Cmp`, relais `FormatDecimal`/`DecimalMetadata`. |
| Domaine | `internal/fibonacci`, `internal/fibonacci/memory`, `internal/fibonacci/fibmath`, `internal/bigfft` | Algorithmes, frameworks de boucle, stratégies, fabrique `DefaultFactory`, gestion mémoire/GC, moteur FFT Schönhage-Strassen et formatage décimal rapide. |
| Présentation | `internal/cli`, `internal/cli/completion`, `internal/tui` | Rendu terminal (spinner, ETA, `--details` en $O(1)$, export `-o` dédupliqué sur `bufio` 256 Kio), générateurs de complétion shell, tableau de bord TUI Bubble Tea. |
| Feuilles | `internal/apperrors`, `internal/progress`, `internal/clock`, `internal/format`, `internal/metrics`, `internal/ui`, `internal/testutil`, `internal` | Erreurs typées et codes de sortie ; observer de progression ; horloge haute résolution (`QueryPerformanceCounter` sous Windows) ; formatage ; indicateurs zéro-alloc ; thèmes (`NO_COLOR`) ; utilitaires de test ; sentinelle d'architecture. |

### 2.3 Interfaces clés, orchestration, TUI, erreurs et progression

- **Interfaces orientées consommateur** ([`docs/architecture/patterns/interface-hierarchy.md`](../../FibCPU/docs/architecture/patterns/interface-hierarchy.md)) :
  - `orchestration.CalculatorSource` (`List`, `Get`) et `app.CalculatorRegistry` (étend `CalculatorSource` avec `GetAll`), toutes deux satisfaites par `fibonacci.DefaultFactory` (enregistrement paresseux avec *double-check locking* et `taggedRegistrations` pour les build tags).
  - `orchestration.ProgressReporter` (`CLI` via `ProgressReporterFunc(cli.DisplayProgress)`, `TUIProgressReporter`, `NullProgressReporter`), `orchestration.ResultPresenter` (`CLIResultPresenter`, `TUIResultPresenter`) et `orchestration.ErrorHandler`.
  - `fibonacci.Calculator` (public) enveloppant `fibonacci.CoreCalculator` (point d'extension pur) via le décorateur `FibCalculator` (chemin rapide $n \le 93$, garde mémoire, configuration du cache FFT, `GCController`).
  - `fibonacci.Multiplier` (interface étroite) étendue par `DoublingStepExecutor` (`ExecuteStep`, `ExecuteFinalStep`) et l'extension interne `takahashiStepExecutor`.
  - `calibration.Reporter` (découple la calibration de `internal/cli` / `internal/ui`).
- **Exécution, progression et TUI** :
  - La goroutine de progression démarre **avant** tout appel `Calculate` sur un canal tamponné (`numCalcs * 5`). `progress.ProgressSubject.Freeze()` produit un instantané *lock-free* pour la boucle chaude (et son allocation est totalement sautée quand `progressChan == nil`). Les notifications sont filtrées à un delta minimal de `1 %`, tout en garantissant le premier et le dernier bit.
  - En mode `-tui`, `internal/tui` applique le cycle Elm de Bubble Tea (`Model`/`Update`/`View`, sous-modèles *Header*, *Chart*, *Metrics*, *Logs*, *Footer*). Un pont `programRef` convertit les appels `ProgressReporter`/`ResultPresenter` en messages Bubble Tea protégés par un compteur de génération (sécurisant le redémarrage `r`). La télémétrie mémoire/GC échantillonne `runtime/metrics` toutes les 500 ms sans pause STW, et `gopsutil/v4` mesure l'hôte.
  - La journalisation diagnostique (`--log-level`, défaut `off`) construit un seul `*slog.Logger` sur `stderr` (JSON sans horodatage sous `--machine`) injecté par `fibonacci.Options.Logger`.
- **Erreurs typées et codes de sortie POSIX** ([`internal/apperrors/errors.go`](../../FibCPU/internal/apperrors/errors.go)) : trois types (`ConfigError`, `CalculationError` avec `CalculationContext` et `Unwrap()`, `MemoryError`), plus classification par `errors.Is` sur `context.DeadlineExceeded` et `context.Canceled` (`apperrors.ExitCodeFor`). Codes de sortie : `0` (`ExitSuccess`), `1` (`ExitErrorGeneric`), `2` (`ExitErrorTimeout`), `3` (`ExitErrorMismatch`, divergence entre algorithmes), `4` (`ExitErrorConfig`, flags ou budget mémoire), `130` (`ExitErrorCanceled`, signal `SIGINT`/`SIGTERM`).

---

## 3. Algorithmes et optimisations

### 3.1 Calculateurs et mode modulaire

| Mode (`-algo` / flag) | Algorithme vérifié | Particularités `v5.1.0` |
|---|---|---|
| `fast` (défaut) | **Fast Doubling de Takahashi** (`DoublingFramework` + `AdaptiveStrategy`) | Préfixe MSB pur `uint64` (`advanceUint64Prefix`), **2 carrés par bit intérieur** sur $(F(k), F(k-1))$, **1 produit au bit final** `i == 0` quelle que soit la parité ([`ADR-0015`](../../FibCPU/docs/adr/0015-perf-audit-2026-12-decisions.md) D2). Bascule vers `bigfft` dès `FK.BitLen() > FFTThreshold` (`220 000` bits → à partir de $n = 633\,790$). |
| `matrix` | **Exponentiation matricielle** $Q^{n-1}$ (`MatrixFramework`, LSB → MSB) | **Strassen-Winograd** court-circuitant $P_1 = 0$ sur $Q^r$ (**6 produits** au lieu de 7 ; 7 conservés sur matrice arbitraire) ; carré symétrique réduit de 4 à **3 carrés** via l'invariant $a - d = b$ ; extrémités optimisées (échange $O(1)$ au premier bit à 1, 2 produits au bit final) ; `localFFTCache` ($\le 8$ transformées directes au lieu de 12–14) ; tableaux de tâches pré-alloués à 0 échappement tas. Bascule FFT dès $n = 841\,183$. |
| `fft` | **FFT-Based Doubling** (`DoublingFramework` + `FFTOnlyStrategy`) | Même boucle Takahashi que `fast`, sans test de seuil (FFT forcée à chaque étape). Partage le `stateCache` GC-immune et la parité de parallélisme avec `fast` depuis `v5.1.0`. |
| `gmp` (`-tags gmp`) | **Takahashi sur GNU MP** (`internal/fibonacci/calculator_gmp.go`, `github.com/ncw/gmp`) | Boucle autonome à 2 carrés + 1 produit final sur `*gmp.Int` avec préfixe `uint64` et rotation de pointeurs (zéro copie `.Set()`), préservant l'annulation par bit et la progression. Auto-enregistré via `init()` dans `taggedRegistrations`. Un prototype CGO direct `C.mpz_fib_ui` a été écarté (faux positifs `gocritic` sous `golangci-lint` et perte d'annulation/progression). |
| `-last-digits K` | **Fast Doubling modulaire** (`FastDoublingMod`, mémoire $O(K)$) | Moteur à **3 paliers** : `uint64` pur 0 alloc pour $K \le 18$ (`bits.Mul64`/`Div64`), `big.Int` avec réductions linéaires et échanges de pointeurs pour $19 \le K \le 50\,000$, et **réduction de Barrett sur `bigfft`** pour $K > 50\,000$. |

Pour $n \le 93$ (`fibmath.MaxUint64Index`), `FibCalculator` court-circuite tout le pipeline via une boucle itérative `uint64` sans allocation intermédiaire (`calculateSmall`).

### 3.2 Noyau `internal/bigfft` (FFT Schönhage-Strassen récursive)

Dérivé de `remyoudompheng/bigfft`, le paquet [`internal/bigfft/`](../../FibCPU/docs/algorithms/BIGFFT.md) effectue la multiplication et la mise au carré modulo $2^k + 1$ dans l'anneau de Fermat :

- **Complexité $O(n \log n \log \log n)$** : depuis `v5.1.0` (`PERF-13`), au-delà de `1 800` mots de résidu Fermat (`defaultFFTThresholdWords`), `fermat.Mul` et `fermat.Sqr` récursent directement par FFT négacyclique (`ntransformWithBump`/`invNTransformWithBump`) avec un exposant $k'$ non plafonné à 16, dépassant l'ancienne limite $\Theta(n^{\log_2 3})$ de Karatsuba.
- **Arithmétique neutre en architecture** : 6 primitives `math/big` (`addVV`, `subVV`, `addVW`, `subVW`, `shlVU`, `addMulVVW`) liées via `//go:linkname` + `//go:noescape` ([`arith_decl.go`](../../FibCPU/internal/bigfft/arith_decl.go)), avec repli Go pur sous `-tags purego` ([`arith_purego.go`](../../FibCPU/internal/bigfft/arith_purego.go), [`docs/PORTABILITY.md`](../../FibCPU/docs/PORTABILITY.md)).
- **Optimisations bas niveau** : `reconstructRange` sans échappement de fermeture, `normalizeInvTransform` parallèle sur place via `divByPow2`, cache LRU `TransformCache` indexé par `hash/maphash` (0 alloc) et plafonné à `48 × size(F(n))` octets (utilisé par `matrix`, `FFTOnlyStrategy.Multiply`/`Square` et la calibration), 33 classes de `sync.Pool` à pré-chauffage paresseux, et allocateur bump $O(1)$ (`EstimateBumpCapacity` jusqu'à $k=16$, `AllocUnsafe`, pool `*[]fermat`).
- **Formatage décimal et métadonnées** : `FormatScientific128` calcule le nombre de chiffres et la notation scientifique en **$O(1)$** (arithmétique d'intervalles 256 bits avec repli exact aux frontières) pour `-d` sans `-c`/`-v` ; `FormatDecimalFast` (diviser-pour-régner Newton-Barrett sur `bigfft`) accélère `-c`/`-v`/`-q`/`-o`, avec déduplication de la chaîne formatée vers `-o`. Les indicateurs `digitalRoot` (mod 9 sur 3 accumulateurs, `wordBaseMod9` = `7` en 64 bits / `4` en 32 bits) et `lastNDigits` (CRT Garner) dans `internal/metrics` n'allouent aucun `big.Int`.

### 3.3 Parallélisme adaptatif, gestion mémoire/GC, calibration et PGO

- **Parallélisme à 3 niveaux** ([`docs/ARCH.md`](../../FibCPU/docs/ARCH.md)) :
  1. *Inter-algorithmes* : `errgroup` sous `-algo all` (appel direct pour un seul calculateur).
  2. *Intra-algorithme* : `executeParallel2` (Takahashi) et tâches matricielles bornés par un sémaphore à `GOMAXPROCS(0)` jetons, activés au-delà de `ParallelThreshold`, **suspendus pendant la FFT** (qui sature déjà les cœurs) et réactivés seulement au-delà de `ParallelFFTThreshold` (`5 000 000` bits).
  3. *Interne FFT* : décomposition récursive (`k >= 4`, profondeur maximale `3`), reconstruction et normalisation sous sémaphore non bloquant de taille `runtime.NumCPU()` (exécutant le morceau sur l'appelant si aucun jeton n'est libre, ce qui exclut tout interblocage en récursion imbriquée).
- **Mémoire et GCController** ([`internal/fibonacci/memory/`](../../FibCPU/internal/fibonacci/memory/gc_control.go)) :
  - `CalculationArena` pré-alloue un bloc contigu `10 * wordsNeeded` réparti équitablement en **`2 * wordsNeeded`** sur chacun des 5 slots (`FK`, `FK1`, `T1`, `T2`, `T3` — [`ADR-0015`](../../FibCPU/docs/adr/0015-perf-audit-2026-12-decisions.md) D4), supprimant les réallocations hors arène ; `ReleaseStateWithResult` copie le résultat final hors de l'arène avant recyclage dans le `stateCache` GC-immune (`atomic.Pointer`, plafonné à `4M` mots ≈ 32 Mo).
  - `GCController` (`auto` par défaut pour $n \ge 10^6$, `aggressive`, `disabled`) sérialise la coupure/restauration de `GOGC` via un compteur de références global ([`ADR-0005`](../../FibCPU/docs/adr/0005-gc-control-concurrent.md)), lit `runtime/metrics` sans pause STW, installe un plancher `GOMEMLIMIT` sûr (`max(3 × Sys, 2 × EstimateMemoryUsage(n))`) sans écraser une limite explicite utilisateur, et limite le `runtime.GC()` final au mode `aggressive` ([`ADR-0015`](../../FibCPU/docs/adr/0015-perf-audit-2026-12-decisions.md) D5).
  - `EstimateMemoryUsage(n)` applique une borne haute de sécurité calibrée (`180 × bytesPerFib + 10 Mio` pour $n > 93$, soit `~24,9 Mo` à $10^6$, `~159 Mo` à $10^7$, `~1,5 Go` à $10^8$, `~14,6 Go` à $10^9$) pour valider `--memory-limit` avant de démarrer.
- **Cascade des seuils et calibration** ([`docs/CALIBRATION.md`](../../FibCPU/docs/CALIBRATION.md), [`internal/config/thresholds.go`](../../FibCPU/internal/config/thresholds.go)) :
  - Priorité décroissante : **flags CLI > variables `FIBCALC_*` > profil JSON v5 valide (`~/.fibcalc_calibration.json`) > heuristiques matérielles calibrées > constantes statiques**. Les marqueurs `*Explicit` empêchent le profil en cache d'écraser une valeur fournie par l'utilisateur.
  - Heuristiques par défaut (`v5.1.0`) : `ParallelThreshold` = `0` (1 CPU), `16 384` bits (`2–16` CPUs), `32 768` bits (`> 16` CPUs) ; `FFTThreshold` = **`220 000` bits** en 64 bits (`110 000` en 32 bits) ; `StrassenThreshold` = `1 024` bits (`>= 4` CPUs) ou `2 048` bits (`< 4` CPUs). Les constantes bibliothèque de dernier recours restent `4 096` / `220 000` / `3 072` bits. `-1` désactive le parallélisme ou la FFT (refusé pour Strassen).
  - `--auto-calibrate` applique une escalade à 3 paliers : (1) profil v5 valide (`ProfileVersion == 5`, `NumCPU`, `GOARCH`, `WordSize`, `CPUHeuristicKey`, fraîcheur `FIBCALC_PROFILE_MAX_AGE = 168h` et re-validation des bornes), (2) `FastStrategy` (micro-benchmarks 7 itérations, budget `400 ms`, chronométrés via `internal/clock`, seuil d'acceptation `Confidence >= 0.5`), (3) `CompleteStrategy` (balayages ciblés sur `fast` et `matrix`). `--calibrate` exécute une chauffe non chronométrée + 3 passes entrelacées (médiane) sur `ParallelThreshold` et enregistre `Confidence = 0.33`.
- **PGO (Profile-Guided Optimization)** : le profil [`cmd/fibcalc/default.pgo`](../../FibCPU/cmd/fibcalc/default.pgo) (régénéré le `2026-12-04`, `411,16 s` d'échantillons CPU via `make pgo-profile`) est pris en compte automatiquement par `-pgo=auto` (`make build-pgo`).

---

## 4. Vérification, exactitude et porte qualité

La stratégie de vérification ([`docs/TESTING.md`](../../FibCPU/docs/TESTING.md)) s'appuie sur **140 fichiers `*_test.go`** répartis sur les 22 paquets :

- **Oracle golden immuable** : [`internal/fibonacci/testdata/fibonacci_golden.json`](../../FibCPU/internal/fibonacci/testdata/fibonacci_golden.json) contient **26 paires** jusqu'à $N = 200\,000$, générées par [`cmd/generate-golden`](../../FibCPU/cmd/generate-golden/main.go) avec une boucle itérative `math/big` indépendante (0 import interne). Des goldens de rendu couvrent aussi la CLI (`internal/cli/goldens_test.go`).
- **Tests *property-based* (`gopter`)** : `internal/fibonacci/fibonacci_property_test.go` valide 4 identités mathématiques indépendantes de tout oracle — Cassini ($F_{n-1}F_{n+1} - F_n^2 = (-1)^n$), récurrence ($F_n = F_{n-1}+F_{n-2}$), doublement ($F_{2n} = F_n(2F_{n+1}-F_n)$) sur les 3 calculateurs (jusqu'à $n = 25\,000$, 100 tests réussis par propriété et calculateur) et PGCD ($\gcd(F_m, F_n) = F_{\gcd(m,n)}$) sur Fast Doubling.
- **Fuzzing, contrats et E2E** : 7 cibles `testing.F` (5 dans `internal/fibonacci`, 2 dans `internal/bigfft` avec graines encadrant le seuil FFT) rejouées à chaque `go test` et mutées par `make fuzz-smoke` ou hebdomadairement dans la CI ; tests de contrat de panique dans `bigfft` ([`ADR-0002`](../../FibCPU/docs/adr/0002-recover-strategy.md), séparant préconditions converties en erreurs et invariants re-paniqués) ; gardes AST interdisant `runtime.ReadMemStats` dans `memory/` et `tui/` ; tests d'allocations à froid ; tests E2E boîte noire (`test/e2e`) ; tests d'architecture ([`internal/arch_test.go`](../../FibCPU/internal/arch_test.go)) et de résolution des identifiants d'audit (`internal/audit_ids_test.go`).
- **Couverture** : plancher bloquant fixé à **90,0 %** des instructions (total module). Dernière mesure vérifiée : **93,3 %** le `2026-12-04` (`go1.26.1 linux/amd64`, 22 paquets ; relevé antérieur : `94,3 %` le `2026-11-07` sous `go1.27.3 windows/amd64`). Deux angles morts sont documentés : les sous-processus `test/e2e` (non agrégés via `GOCOVERDIR`) et `calculator_gmp.go` (hors build par défaut).
- **Portes qualité locales** :
  - [`scripts/check.sh`](../../FibCPU/scripts/check.sh) (Linux/macOS/WSL) exécute 7 étapes bloquantes : `go build ./...`, `go vet ./...`, `go test -race -shuffle=on -count=1 -coverprofile=coverage.out ./...`, étape `3b` `-tags gmp` (build/vet/test `-race`, bloquante si `gmp.h` est présent, sinon `SKIP`), `golangci-lint` v2 (`v2.15.0`, 21 linters + `gofmt`, **0 finding**), plancher de couverture `>= 90 %` et `govulncheck` (`v1.7.0`, 0 vulnérabilité atteignable).
  - [`scripts/check.ps1`](../../FibCPU/scripts/check.ps1) (Windows PowerShell 7) exécute le même pipeline sans l'étape `3b` GMP et active `-race` automatiquement lorsque `CGO_ENABLED=1` et `gcc`/`clang` sont sur le `PATH`.
  - Tous les outils (`GOLANGCI_LINT`, `GOVULNCHECK`, `GOSEC`, `BENCHSTAT`) sont épinglés dans [`scripts/tools.env`](../../FibCPU/scripts/tools.env) et invoqués par `go run <pkg>@<version>` pour éviter la péremption des binaires installés face aux mises à jour de Go.
- **Gouvernance ADR** : 15 décisions formelles enregistrées dans [`docs/adr/`](../../FibCPU/docs/adr/) (`0001` à `0015`, plus `0000-template.md`), couvrant notamment l'abandon du `DynamicThresholdManager` (`ADR-0001`, `ADR-0013` D1), la stratégie `recover()` (`ADR-0002`), le refcount GC concurrent (`ADR-0005`), la liste blanche d'imports (`ADR-0014` D4) et les 8 décisions de la campagne `v5.1.0` (`ADR-0015`).

---

## 5. Mesures vérifiées dans le dépôt

Les chiffres ci-dessous proviennent directement des artefacts archivés sous [`FibCPU/docs/audits/`](../../FibCPU/docs/audits/). Les relevés `2026-12-04` (`v5.1.0`, Linux 2 vCPUs) et le relevé historique `2026-09-23` (`v5.0.0`, Windows 24 fils) changent d'hôte, d'OS, de version Go et de code : ils ne sont **pas comparables entre eux**.

### 5.1 Baseline micro-benchmarks et courbe d'échelle (`v5.1.0`, `2026-12-04`)

**Conditions** : `go1.26.1 linux/amd64`, Intel Xeon 2,30 GHz, `GOMAXPROCS=2`, commit `d861483`, 1 passe de chauffe écartée puis `-count=8 -benchtime=3x` (et `-count=5 -benchtime=1x` pour `100M`). Sources : [`bench-baseline.txt`](../../FibCPU/docs/audits/bench-baseline.txt) et [`bench-scale-2026-12.txt`](../../FibCPU/docs/audits/bench-scale-2026-12.txt), synthétisés dans [`docs/PERFORMANCE.md`](../../FibCPU/docs/PERFORMANCE.md).

| $N$ | Chiffres décimaux | `FastDoubling` (médiane) | `MatrixExp` (médiane) | `FFTBased` (médiane) |
|---:|---:|---|---|---|
| `100 000` | `20 899` | **493,8 µs** / 10,65 Kio *(scale : 373,7 µs)* | 1,052 ms / 72,99 Kio | 1,605 ms / 65,35 Kio |
| `1 000 000` | `208 988` | **5,885 ms** / 113,1 Kio *(scale : 6,236 ms)* | 21,57 ms / 1,821 Mio | 7,540 ms / 1,232 Mio |
| `10 000 000` | `2 089 877` | **58,99 ms** / 1 010,2 Kio (510 allocs) | 143,0 ms / 15,88 Mio (976 allocs) | 60,57 ms / 1,065 Mio (1 474 allocs) |
| `100 000 000` *(scale, n=5)* | `20 898 764` | 881,2 ms / 425,2 Mio (2 142 allocs) | 2,905 s / 883,3 Mio (6 604 allocs) | **825,7 ms** / 418,1 Mio (3 232 allocs) |

Par rapport à `base-v0.txt` (avant la campagne `PERF-00`–`PERF-15`, même hôte et protocole), la moyenne géométrique sur la baseline (`100K`/`1M`/`10M`) baisse de **`−50,49 %` en `sec/op`** (`18,28 ms → 9,051 ms`, 9/9 significatifs à $p \le 0{,}001$), **`−71,80 %` en `B/op`** et **`−77,38 %` en `allocs/op`**.

### 5.2 Référence GMP (`v5.1.0`, `2026-12-04`)

**Conditions** : même hôte Linux 2 vCPUs, `libgmp 2:6.3.0+dfsg-2ubuntu6.1`, `-count=8 -benchtime=3x` après chauffe `1x`. Source : [`bench-gmp-2026-12.txt`](../../FibCPU/docs/audits/bench-gmp-2026-12.txt) et [`docs/algorithms/GMP.md`](../../FibCPU/docs/algorithms/GMP.md).

| $N$ | `FastDoubling` (Go pur, `FFTThreshold=220k`) | `GMPCalculator` (Takahashi sur `ncw/gmp`) | Ratio `fast / gmp` |
|---:|---|---|---:|
| `1 000 000` | 6,007 ms ± 17 % (937,3 Kio Go) | **3,730 ms ± 7 %** (176,3 Kio Go, 18 allocs) | `1,61×` ($p=0{,}000$) |
| `10 000 000` | 60,30 ms ± 3 % (1 018,3 Kio Go) | **53,43 ms ± 5 %** (1,657 Mio Go, 18 allocs) | **`1,13×`** ($p=0{,}000$) |

*(Note : `B/op` ne mesure que le tas Go, pas les limbs `malloc` de `libgmp` ; `fast` peut exploiter 2 vCPUs alors que `gmp` reste séquentiel.)*

### 5.3 Binaire CLI PGO, RSS pic et `gc_cycles=0` (`v5.1.0`, `2026-12-04`)

**Conditions** : processus frais par ligne, binaire `-trimpath -pgo=auto` (`default.pgo`), même hôte Linux 2 vCPUs, heuristiques par défaut (`Parallelism=16384`, `FFT=220000`). Source : [`mem-baseline-2026-12.txt`](../../FibCPU/docs/audits/mem-baseline-2026-12.txt).

| Commande (`fibcalc -n <N> ...`) | $N = 10\,000\,000$ | $N = 100\,000\,000$ | Observation vérifiée |
|---|---|---|---|
| `-algo fast` (nu) | **0,081 s** / 24,1 Mio RSS | **0,882 s** / 203,4 Mio RSS | Calcul + résumé binaire seul |
| `-algo fast -d` (sans `-c`) | **0,088 s** / 24,7 Mio RSS | **0,892 s** / 203,7 Mio RSS | Métadonnées $O(1)$ (`FormatScientific128`, `+7–10 ms`) |
| `-algo fast -d -o out.txt` | **0,759 s** / 129,7 Mio RSS | **18,881 s** / 1 530,2 Mio RSS | `FormatDecimalFast` unique + `bufio` 256 Kio, SHA-256 = `-q` |
| `-algo fast -q > q.txt` | **0,774 s** / 124,4 Mio RSS | **16,541 s** / 1 525,2 Mio RSS | Écriture des 2,09 M / 20,90 M chiffres sur `stdout` |
| `--algo all -log-level debug` | **0,321 s** / 91,0 Mio RSS | **4,811 s** / 883,1 Mio RSS | **`gc_cycles=0`** sur les 3 calculateurs |

Vérification ABBA `-pgo=off` vs `-pgo=auto` : gain géomoyen CLI de **`−3,02 %`** (`CLI/100M-fast` : `899,7 ms → 883,3 ms`, `−1,83 %`, $p=0{,}004$, zéro régression).

### 5.4 Relevé historique multi-cœur (`v5.0.0`, `2026-09-23`, autre hôte)

**Conditions** : Windows 11, Intel Core Ultra 9 275HX (24 fils), `go1.27.0 windows/amd64`, `-count=10 -benchtime=1x`, pré-Takahashi. Source : [`bench-scale-2026-09.txt`](../../FibCPU/docs/audits/bench-scale-2026-09.txt). À $N = 100\,000\,000$ : `FastDoubling` **`193,2 ms ± 11 %`** (`561,5 Mio`), `FFTBased` `272,0 ms ± 3 %` (`347,1 Mio`), `MatrixExp` `351,4 ms ± 19 %` (`1,059 Gio`).

---

## 6. Forces, limites et compromis architecturaux

### Forces

- **Performance compétitive en Go pur** : à $F(10^7)$ sur 2 vCPUs, `FastDoubling` arrive à `1,13×` de `libgmp` (C/assembleur) sans dépendance native obligatoire, avec une complexité FFT asymptotique en $O(n \log n \log \log n)$ et zéro cycle GC d'urgence mesuré jusqu'à $F(10^8)$.
- **Architecture vérifiable mécaniquement** : les 47 arêtes exactes d'`internal/arch_test.go`, les interfaces côté consommateur et le décorateur `FibCalculator` garantissent que l'ajout d'un algorithme ou d'une couche UI ne compromet pas l'isolation du domaine.
- **Ergonomie et observabilité complètes** : mode comparatif `--algo all` avec validation croisée (code 3), mode `--details` en $O(1)$, mode `--last-digits K` en mémoire $O(K)$, TUI interactif non-STW et garde-fou `--memory-limit`.
- **Rigueur expérimentale** : chaque choix structurant et chaque rejet (DTM, `C.mpz_fib_ui`, seuils `180K`/`260K`, `go.mod tool`) est tracé par ADR et appuyé par des mesures reproductibles.

### Limites et compromis

- **Plafond CPU/RAM d'un nœud unique** : le calcul reste limité à la mémoire d'une seule machine (`EstimateMemoryUsage` estime `~14,6 Go` pour $F(10^9)$ et `~72,7 Go` pour $F(5 \cdot 10^9)$) ; le plus grand indice chronométré dans le dépôt est $N = 10^8$.
- **Domination de la conversion base 10 à très grande taille** : à $F(10^8)$, le calcul binaire pur ne coûte que `0,882 s` (`203,4 Mio` RSS), alors que la sérialisation décimale complète (`-q` / `-o`) demande `16,5–18,9 s` et `~1,53 Gio` RSS.
- **Dépendance par défaut à `go:linkname`** : `internal/bigfft/arith_decl.go` appelle 6 routines internes non exportées de `math/big` ; le risque de casse lors d'une future version de Go est assumé et mitigé par le repli `-tags purego` (`arith_purego.go`).
- **Couverture partielle des variantes et de la CI dans le monorepo** : le backend `-tags gmp` exige CGO + `libgmp-dev` (absent de `scripts/check.ps1` et de `coverage.out` par défaut) ; les cibles 32 bits (`386`, `arm`) compilent mais ne sont ni testées en CI ni distribuées (et restent bornées à 4 Gio) ; WASI/JS n'est pas supporté (pile TUI tierce) ; enfin, [`FibCPU/.github/workflows/ci.yml`](../../FibCPU/.github/workflows/ci.yml) ne s'exécute pas automatiquement dans le monorepo `agbruneau/Fibonacci` (GitHub ne lit que `.github/` à la racine).
- **Compromis d'ingénierie assumés** :
  - *Annulation à gros grain* : le contexte est vérifié entre les pas de doublement et entre produits FFT, pas au cœur d'une récursion FFT géante ([`ADR-0006`](../../FibCPU/docs/adr/0006-fft-recursion-cancellation.md)).
  - *Préservation des 47 arêtes* : l'exposition du formatage décimal de `bigfft` vers `cli` passe par deux petits fichiers relais (`internal/fibonacci/decimal.go` et `internal/orchestration/decimal.go`, [`ADR-0015`](../../FibCPU/docs/adr/0015-perf-audit-2026-12-decisions.md) D3).
  - *Rétention temporaire des pools en mode `auto`* : l'absence de `runtime.GC()` final dans `GCController.End()` conserve les tampons chauds pour les calculs successifs (TUI, calibration, benchmarks), au prix d'une rétention mémoire jusqu'au prochain cycle GC naturel (évitable via `--gc-control aggressive`, [`ADR-0015`](../../FibCPU/docs/adr/0015-perf-audit-2026-12-decisions.md) D5).

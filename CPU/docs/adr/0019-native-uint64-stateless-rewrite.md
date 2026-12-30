# ADR-0019: Réécriture intégrale native `[]uint64` sans état global métier (`CPU_new/` → `CPU/`)

- **Status**: Accepted
- **Date**: 2026-12-30
- **Deciders**: André-Guy Bruneau (mainteneur)
- **Context source**: Spécification `2026-12-30-cpu-new-rewrite-design.md` (rév. 3), plan `2026-12-30-cpu-new-implementation-plan.md` (`Tasks 1..47`), campagne de qualification `J7` sur station Windows 11 `amd64` + WSL2 Linux (`Intel Core Ultra 9 275HX`, 24 threads, 63,38 Gio DDR5, `go1.27.5`).

## Context

À l'issue de la série d'évolutions `v4.x`–`v5.1.0` et `ADR-0015`–`ADR-0018`, le code initial de `CPU/` accumulait une dette structurelle importante :

1. **Sédimentation de packages et sur-abstraction** : `24` packages (`22` en production) et `50` arêtes internes, interfaces redondantes (`Calculator`/`CoreCalculator`/`Multiplier`/`DoublingStepExecutor`/`CalculatorSource`), adaptateurs `math/big.Word` ↔ `uint64` (`ntt_words_{64,32}.go`, `limbs_{64,32}.go`), et dépendances tierces lourdes (`charmbracelet/*` TUI, `shirou/gopsutil`, `ncw/gmp`).
2. **État global métier et couplage implicite** : pools, caches, sémaphores, seuils atomiques et fonctions `init()` globaux dispersés dans `internal/bigfft` et `internal/fibonacci`, rendant l'isolement multi-exécutions impossible sans effets de bord globaux.
3. **Suppressions de lint et conversions signées/non-signées** : `17` `#nosec` (`G115` et `G304`), appel résiduel `runtime.ReadMemStats` dans l'attestation CLI, et `internal/invariants_test.go` dépendant d'un script monorepo externe absent du dépôt autonome.

L'objectif était de réécrire intégralement `FibCalc` dans `CPU_new/` (sans modifier `CPU/` avant validation Go/No-Go `10/10`) autour d'une représentation unique `[]uint64`, d'une architecture à **7 packages de production** sans état global métier, et avec une performance et une parité cryptographique au moins égales à `CPU/`.

## Decision

| # | Domaine | Décision | Remplace / rend caduc |
|---|---|---|---|
| **D1** | **Topologie bijective à 7 packages de production et 7 arêtes** | Réduire le module `github.com/agbruneau/Fib/CPU` (`go 1.26.1` sans directive `toolchain`) à **9 packages** (`7` prod : `cmd/fibcalc`, `cmd/generate-golden`, `internal/arith`, `internal/fibc`, `internal/cert`, `internal/fib`, `internal/cli` ; `2` test : `internal`, `test/e2e`) et **7 arêtes d'import internes exactes** verrouillées par `internal/arch_test.go`. Dépendances directes plafonnées à `golang.org/x/sync`, `golang.org/x/sys` et `pgregory.net/rapid` (test uniquement). | Remplace `ADR-0014 D4` (liste blanche `24` packages / `50` arêtes) |
| **D2** | **Représentation unifiée `Nat = []uint64` sans `math/big` dans le noyau** | Unifier le calcul, le codec (`internal/fibc`), le moteur (`internal/fib`) et la CLI (`internal/cli`) sur des tranches `[]uint64` little-endian (`limbBits = 64` constant y compris sur `GOARCH=386`). Éliminer `math/big` de `internal/{arith,fib,cli}` et `cmd/fibcalc`, le cantonner à `internal/fibc/sci_fallback.go` (Stage 2 privé), `internal/cert` (Binet `big.Float` 832 bits) et `cmd/generate-golden`. Introduire 11 noyaux `arith_amd64.s` (`addMulVVWBMI2` + `s int` sur `shlVU`/`shrVU`), 10 noyaux `arith_arm64.s` (`mulAddVWW`), 20 noyaux NTT/Garner `amd64`/`arm64`, et Karatsuba symétrique non signé (`12/40/80`). | Remplace `ADR-0014 D2` (note : `go:linkname` déjà retiré en amont ; désormais interdit partout) et `ADR-0017 D5` (`limbs_{64,32}.go`) |
| **D3** | **Instances propriétaires sans état global métier** | Supprimer `0 func init()` métier et tout état global mutable/concurrent (pools, cache LRU NTT, `workersInUse` lock-free, tables de noyaux pré-résolues dans `*arith.Engine`; arène `~2,66×` et pools d'états dans `*fib.Runner`; `LocalFFTCache` `[14]` sur pile), à l'exception nominative stricte de **2 sites** vérifiés par `internal/invariants_test.go` : `("internal/fib", "gcGlobalMu")` et `("internal/cert", "getBinetConstants")` (`sync.OnceValue`). Remplacer `recover()` séquentiel par des erreurs explicites (`ErrEngineClosed`, `ErrInvalidFFTParams`, `ErrShapeMismatch`, `ErrNTTLimitExceeded`) et confiner `recover()` au transport des workers. | Remplace **`ADR-0002`** (`recover()` bigfft), **`ADR-0003`** (globaux atomiques), **`ADR-0007`** (pools globaux `sync.Pool`) et **`ADR-0016 D5`** (cache global `TransformCache`) |
| **D4** | **Retrait TUI, calibration disque, complétion shell, `-algo fft` et `-tags gmp`** | Supprimer la TUI (`charmbracelet/*`, `-tui`, `-tui-theme`), la calibration persistante sur disque (`-calibrate`, `-auto-calibrate`, `-calibration-profile`, `-profile-max-age`), les générateurs de complétion (`-completion`), `-algo fft`, `github.com/shirou/gopsutil` et le backend `-tags gmp` (`github.com/ncw/gmp`). Rejeter explicitement les 7 drapeaux retirés et `-algo fft` avec le code de sortie `4`. | Rend caduques les sections TUI/calibration/GMP de **`ADR-0010`**, **`ADR-0011`** et **`ADR-0013`** |
| **D5** | **Hygiène zéro-suppression, preflight sans `gopsutil`/`unsafe` et horloge QPC typée** | Imposer `0 unsafe`, `0 //go:linkname`, `0 //nolint`, `0 #nosec` (prod + tests), `0 runtime.ReadMemStats` (`runtime/metrics` exclusif), preflight OS sans `gopsutil` (Windows CIM `>= 4 GiB`, `os.OpenRoot`, `writeAtomicFile` unique fail-closed), `GetSystemTimePreciseAsFileTime` typé sans `unsafe`, `.golangci.yml` sans preset `common-false-positives`, `gosec -tags purego ./...`, et contrôle `ZeroAVX512ZMM` (`go tool objdump -gnu`, double témoin négatif, plancher `>= 20` symboles) dans `check.ps1` et `check.sh`. | Remplace **`ADR-0014 D1`** (`clock` sans `unsafe`) et renforce `ADR-0018 D3` |

### Tableau récapitulatif des décisions antérieures caduques ou remplacées

- **`ADR-0002`** (`recover()` sentinelle dans `bigfft`) → **Remplacé** par des erreurs structurées sans `defer recover()` sur les chemins séquentiels (`D3`).
- **`ADR-0003`** (variables globales atomiques dans `bigfft`) → **Remplacé** par `*arith.Engine` sans état global (`D3`).
- **`ADR-0007`** (`sync.Pool` de pointeurs globaux dans `bigfft`) → **Remplacé** par `scratchPools` encapsulé dans `*arith.Engine` (`D3`).
- **`ADR-0010` / `ADR-0011` / `ADR-0013`** (parties relatives à la TUI, à la calibration disque, à la complétion et à `-tags gmp`) → **Rendus caducs** par le retrait de ces sous-systèmes (`D4`).
- **`ADR-0014 D1 / D2 / D4`** → **Remplacés** : `D1` (QPC sans `unsafe` dans `internal/cli/clock_windows.go`), `D2` (`0 go:linkname` + `31`/`30` noyaux ASM natifs `[]uint64`), `D4` (`allowedImports` réduit à `9` packages / `7` arêtes) (`D1`, `D2`, `D5`).
- **`ADR-0016 D5`** (cache global LRU `TransformCache`) → **Remplacé** par `LocalFFTCache` par opération matricielle + cache de plans NTT scopé à `*arith.Engine` (`D3`).
- **`ADR-0017 D5`** (adaptateurs `limbs_{64,32}.go` sur `big.Word`) → **Remplacé** par l'encodage/décodage natif direct sur `[]uint64` dans `internal/fibc` (`D2`).

*(Les décisions `ADR-0005`, `ADR-0008`, `ADR-0009`, `ADR-0012`, `ADR-0015`, `ADR-0016 D1–D4/D6`, `ADR-0017 D1–D4` et `ADR-0018` restent applicables dans la mesure où leur mécanisme est conservé dans `internal/{arith,fib,fibc,cert,cli}`.)*

## Vérifications mesurées (`[MESURÉ]`, qualification `J7`, `2026-12-30`)

Station de mesure : Windows 11 `amd64` + WSL2 Linux, `Intel Core Ultra 9 275HX` (24 processeurs logiques), 63,38 Gio RAM, `go1.27.5`.

### 1. Oracles grande échelle ADR-0017 (`CPU_new/` vs `CPU/`, `"FIBC"` v1 `SHA-256` 64/64)

| Oracle | Mode | Durée (`CPU_new/`) | `PeakWorkingSet64` | `gc_cycles` | `SHA-256[:12]` (`"FIBC"` v1) | Verdict |
|---|---|---:|---:|---:|---|---|
| `1B` (`1_000_000_000`) | Fermat | `0,695 s` *(pré-PGO, `+0,96 %` vs `CPU/` PGO)* | `1,651 GiB` | `0` | `c084099bdc04` | **PASS** |
| `10B` (`10_000_000_000`) | Fermat | `7,374 s` *(pré-PGO ; A-B-B-A `7,424–7,461 s` vs `CPU/` sans PGO `7,524 s`)* | `9,977 GiB` (`+4,63 % <= +5 %`) | `0` | `725499faec5b` | **PASS** |
| `50B` (`50_000_000_000`) | NTT Direct | `50,710 s` | **`20,229 GiB`** (`<= 41 GiB`) | `—` | `684aaf382834` | **PASS** |
| `100B` (`100_000_000_000`) | NTT Direct | `104,375 s` | **`40,511 GiB`** (`<= 41 GiB`) | `—` | `a958718e6c54` | **PASS** |
| `100B` (`100_000_000_000`) | NTT Compact (`-memory-limit 44G`) | `130,519 s` | **`28,335 GiB`** (`<= 32 GiB`) | `—` | `a958718e6c54` | **PASS** |

### 2. Protocole ABBA froid-vs-froid (`CPU/` v5 vs `CPU_new/`, `benchstat -ignore pkg`, `n = 8`)

- **`BenchmarkFibonacci` (`FastDoubling` & `MatrixExp`, `100K..100M`, `FFTCacheEnabled = false` côté `CPU/`)** :
  - Geomean `sec/op` : `5,823 ms → 5,452 ms` (**`−6,37 %`**), `allocs/op` **`−12,92 %`**, **`0` régression `> +2,00 %` (`p < 0,05`)**.
  - Gains notables : `FastDoubling/1M` **`−35,54 %`** (`p = 0,005`), `FastDoubling/100M` **`−11,16 %`** (`p = 0,001`), `MatrixExp/100M` **`−4,34 %`** (`p = 0,050`).
- **`BenchmarkNTT` (`SqrNTTTo`, `MulNTTFinalTo_Direct`, `MulNTTFinalTo_Compact`, `4K`/`32K`/`128K` mots)** :
  - Geomean `sec/op` : `3,708 ms → 2,856 ms` (**`−22,97 %`**), `allocs/op` : `507,1 → 27,54` (**`−94,57 %`**).
  - Critère `32K_words` (`< 100 allocs/op`) : `SqrNTTTo` **`78,00`**, `MulNTTFinalTo_Direct` **`32,00`**, `MulNTTFinalTo_Compact` **`40,50`** (WSL2 `-race` Compact : `56` allocs).
- **Profil PGO (`cmd/fibcalc/default.pgo`, `253 372` octets)** : validation ABBA `-pgo=off` vs `-pgo=auto` à **`−2,59 %`** geomean (`0` régression `> +2 %`).

### 3. Parité différentielle, portabilité et portes qualité

- **Matrice différentielle `13 × 3 × 3` + `TitanCert`** : `117/117` cas (`0..100M` × `{fib, lucas, pair}` × `{fast, matrix, all}`), `-format sci -precision {1,7,17,34}`, `-list`/`-range`, 3 JSON figés et croisement bidirectionnel `CPU/ ↔ CPU_new/` **PASS**.
- **Portes qualité & matrice** : `scripts/check.ps1` et `scripts/check.sh` **Overall: PASS** (`0 zmm` sur `1 076` symboles module, `golangci-lint v2.15.0` `0` constat, `gosec -tags purego ./...` `0` constat, couverture **`91,1 % >= 90,0 %`**, `govulncheck v1.7.0` `0` vulnérabilité), `make fuzz-smoke` (`10` fuzzers × 30s) **PASS**, et 6 cibles (`windows/amd64`, `-tags purego -race`, `linux/386`, `linux/arm64`, `windows/arm64`, `darwin/arm64`) **PASS**.

## Consequences

### Positive

- Réduction de `24 → 9` packages (`22 → 7` prod) et `50 → 7` arêtes d'import internes, avec suppression intégrale des états globaux métier, des `#nosec`, de `gopsutil` et de `ReadMemStats`.
- Gain mesuré de `−6,37 %` sur `BenchmarkFibonacci` et `−22,97 %` (`−94,57 %` d'allocations) sur `BenchmarkNTT` avec parité bit-pour-bit et cryptographique complète jusqu'à `F(100B)`.

### Negative / Trade-offs

- **Rupture d'API interne et de drapeaux CLI optionnels** : les drapeaux `-tui`, `-tui-theme`, `-calibrate`, `-auto-calibrate`, `-calibration-profile`, `-profile-max-age`, `-completion` et `-algo fft` sont supprimés (`exit 4`).
- **Disparition de `-tags gmp`** : la comparaison locale contre `libgmp` n'est plus embarquée (conservée dans l'archive git `archive/cpu-pre-rewrite-2026-12-30`).

### Risks and Mitigations

- **Réintroduction accidentelle d'état global, de `#nosec` ou de dépendance** : bloquée mécaniquement par les 11 invariants autonomes de `internal/invariants_test.go`, `internal/arch_test.go` et `scripts/check.{ps1,sh}`.
- **Liens Markdown cassés lors des refontes** : bloqués mécaniquement par `TestMarkdownLinksValid` dans `internal/invariants_test.go`.

## References

- Architecture et graphes : [`docs/ARCH.md`](../ARCH.md) et [`docs/architecture/README.md`](../architecture/README.md)
- Performance et protocole ABBA : [`docs/PERFORMANCE.md`](../PERFORMANCE.md)
- Portes de test et invariants : [`docs/TESTING.md`](../TESTING.md)
- Attribution amont `bigfft` : [`NOTICE`](../../NOTICE) et [`internal/arith/LICENSE`](../../internal/arith/LICENSE)

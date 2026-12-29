# FibCalc (`CPU/`) Architecture

> **This document narrates; [`docs/architecture/`](architecture/README.md) draws** — except
> the CLI flow figure, which is drawn here, at the head of [§6](#6-data-flow-cli-input-to-final-result),
> above the legend that explains it.
> The eleven figures of the corpus (Mermaid blocks) are the **authoritative view of the
> system's shape** — import edges, subgraphs, branch order, loop returns.
> They are also the most verified pages of the repository: every import edge was
> checked against `go list` and every class arrow against the source, edge by edge, in
> the [validation report](architecture/validation/validation-report.md).
> The sections below are the **legend** of those figures: they give the why, the
> constants, the defaults and what is not guaranteed. Maintenance rule: **where a
> figure exists, ARCH.md cites it instead of drawing a second one.** There are not two
> competing views of the architecture, but one figure and its commentary.

## 0) Figure map

The corpus holds **eleven** Mermaid figures, plus two table documents without a figure:
ten live in [`docs/architecture/`](architecture/README.md), the eleventh — the CLI flow —
is inline in [§6](#6-data-flow-cli-input-to-final-result). Each row says which section of
this document comments which figure; follow the link from the section, or enter through
the [hub](architecture/README.md).

| Figure (Mermaid block) | What it draws | Explained in |
|---|---|---|
| [`system-context.md`](architecture/system-context.md) | C4-1: the user and the three external systems touched (OS, file system, optional GMP) | [§1](#1-project-overview) |
| [`container-diagram.md`](architecture/container-diagram.md) | C4-2: the logical containers; every `Rel` between two `Container`s is a real Go import | [§2](#2-high-level-architecture-clean-architecture) |
| [`dependency-graph.md`](architecture/dependency-graph.md) | the module's 49 direct internal imports across 24 packages, one per edge (neither superset nor subset) | [§2](#2-high-level-architecture-clean-architecture), [§3](#3-directory-structure) |
| [`component-diagram.md`](architecture/component-diagram.md) | `classDiagram`: interfaces, fields, class collaborations — **not** imports | [§4](#4-core-packages-responsibilities-key-types-interfaces) |
| [`patterns/interface-hierarchy.md`](architecture/patterns/interface-hierarchy.md) | the key interfaces and their implementations, grouped by domain | [§5](#5-design-patterns), [§8](#presentation-layer-integration) |
| **inline in [§6](#6-data-flow-cli-input-to-final-result)** (CLI flow) | `main.go` → exit code: configuration, dispatch, execution, presentation, errors | the section itself, ten numbered steps |
| [`flows/tui-flow.md`](architecture/flows/tui-flow.md) | the dashboard's Elm cycle: `programRef` bridge, messages, `Update`, `View`, key bindings | [§6](#tui-mode-figure) |
| [`flows/config-flow.md`](architecture/flows/config-flow.md) | the five configuration sources and their precedence, down to `fibonacci.Options` | [§8](#configuration-cascade), [§9](#9-configuration-and-environment) |
| [`flows/fastdoubling.md`](architecture/flows/fastdoubling.md) | decorator → `DoublingFramework` → multiplication decision → FFT step → result extraction | [§7A](#a-fast-doubling-fastdoublingcalculator) |
| [`flows/matrix.md`](architecture/flows/matrix.md) | binary exponentiation of the Q matrix, Strassen decision, return by pointer theft | [§7B](#b-matrix-exponentiation-matrixexponentiationcalculator) |
| [`flows/fft-pipeline.md`](architecture/flows/fft-pipeline.md) | `bigfft.Mul`/`Sqr`: threshold, allocation, polynomial conversion, transform, pointwise, inverse | [§7C](#c-fft-based-doubling-fftbasedcalculator) |

Without a figure, but part of the same corpus:

| Document | Role |
|---|---|
| [`patterns/design-patterns.md`](architecture/patterns/design-patterns.md) | **authoritative inventory** of the patterns and their implementation sites — [§5](#5-design-patterns) points to it instead of keeping a second list |
| [`validation/validation-report.md`](architecture/validation/validation-report.md) | record of the invariants checked against the source (commands, dates, corrections) — [§11](#11-testing-strategy) points to it |

## 1) Project Overview

**FibCalc** (monorepo directory `CPU/`, historically named `FibCPU`) is a high-performance Fibonacci and Lucas computation system implemented in Go.

- **Go module path:** `github.com/agbruneau/Fib/CPU`
- **Go version:** 1.26.1+ (`go.mod` declares `go 1.26.1`, no `toolchain` directive). Raised from 1.26.0 on 2026-09-07: govulncheck found GO-2026-4602 (`os`, FileInfo escaping a Root) reachable through `gopsutil`'s `cpu.init`, fixed in go1.26.1.
- **Primary binary:** `cmd/fibcalc`
- **Codebase stats:** run `make stats` for the canonical Go-package and LOC counts (the totals drift on every refactor; encoding them statically here has historically caused divergence between this document and reality).
- **Purpose:** compute very large Fibonacci values efficiently, compare multiple algorithms, and expose both CLI and TUI execution modes.
- **Core strengths:**
  - Multiple `O(log n)` Fibonacci algorithms (Fast Doubling, Matrix Exponentiation, FFT-Based Doubling)
  - Adaptive multiplication strategy (`math/big` Karatsuba vs FFT) with configurable thresholds
  - Optional GMP backend via build tag
  - Runtime calibration/adaptive thresholds with micro-benchmark support
  - Concurrency-aware orchestration with multi-level parallelism and progress reporting
  - Memory management via arena allocators, object pools, and GC control
  - 100% binary `"FIBC"` v1 / `"LUCC"` v1 output (`internal/fibc`), `TitanCert v1/v1.1/v1.2` cryptographic attestation (`internal/oracle`), $O(1)$ scientific notation (`scientific.go`), and streaming list/range modes (`-list`, `-range`)

At runtime, FibCalc can execute one or many calculators in parallel, aggregate progress, validate result consistency across algorithms, and present results through CLI or TUI presentation layers.

> **Figure — [`architecture/system-context.md`](architecture/system-context.md).** The
> binary seen from outside: one actor (the user) and three external systems (the OS for
> signals and CPU/memory counters, the file system for the calibration profile, GMP
> under a build tag). Nothing else crosses the boundary — no network, no service, no
> database.

---

## 2) High-Level Architecture (Clean Architecture)

FibCalc follows **Clean Architecture** principles with strict unidirectional dependency flow: outer layers depend on inner layers, never the reverse. The orchestration layer defines interfaces (`ProgressReporter`, `ResultPresenter`) that presentation layers implement, ensuring the business logic never imports UI code.

> **Figures — [`architecture/dependency-graph.md`](architecture/dependency-graph.md) and
> [`architecture/container-diagram.md`](architecture/container-diagram.md).** The diagram
> below states the layering **rule** (which layer may import what); it draws no edge.
> The real edges are in the two figures: `dependency-graph.md` carries the **49 direct
> internal imports** across **24 packages** (`22` production, including leaves `internal/fibc` and `internal/oracle`), one per edge, enforced mechanically by `internal/arch_test.go`; `container-diagram.md` groups them into C4 containers, with
> the leaf packages gathered in one `support` block. That is where to read whether an
> edge exists — here, only whether it is allowed to.

```text
+-----------------------------------------------------------------------+
|                              Interfaces                               |
|                                                                       |
|  cmd/fibcalc  cmd/generate-golden  internal/cli  internal/tui  ui    |
+----------------------------------+------------------------------------+
                                   |
                                   v
+-----------------------------------------------------------------------+
|                           Application Layer                           |
|                                                                       |
|    internal/app          internal/config         internal/calibration |
|  (lifecycle/modes)       (flags/env/validation) (profile + tuning)   |
+----------------------------------+------------------------------------+
                                   |
                                   v
+-----------------------------------------------------------------------+
|                             Use-Case Layer                            |
|                                                                       |
|                   internal/orchestration                              |
|     (calculator selection, parallel execution, aggregation, compare)  |
+----------------------------------+------------------------------------+
                                   |
                                   v
+-----------------------------------------------------------------------+
|                             Domain Layer                              |
|                                                                       |
| internal/fibonacci  internal/progress  internal/bigfft                    |
| (algorithms)        (observer model)   (FFT arithmetic)                    |
|   fibonacci/memory   fibonacci/fibmath                                     |
|   (arena, GC ctrl)   (size of F(n))                                        |
+-----------------------------------------------------------------------+

Cross-cutting leaves — NOT a layer below the Domain. No Domain package
imports them (except `fibonacci` importing `apperrors`); the arrows come sideways:

+-----------------------------------------------------------------------+
|                       Shared Utility Packages                         |
|                                                                       |
| internal/metrics   ← internal/cli, internal/tui                       |
| internal/format    ← internal/cli, internal/tui                       |
| internal/fibc      ← internal/cli                                     |
| internal/oracle    ← internal/cli                                     |
| internal/clock     ← internal/calibration, internal/orchestration     |
| internal/apperrors ← cmd/fibcalc, app, calibration, cli, config,      |
|                      fibonacci, orchestration, tui                    |
| internal/ui        ← internal/app, internal/cli, internal/config,     |
|                      internal/tui                                     |
| internal/testutil  ← tests across internal/*                          |
+-----------------------------------------------------------------------+
```

Importers verified on HEAD with
`go list -f '{{join .Imports " "}}' ./internal/<pkg>` over every package of
the four layers (`calibration` stopped importing `format` and `ui` on
2026-09-07, audit ARC-01; `internal/clock` was added on 2026-10-10). `test/e2e` and
`docs/` are consumers of the binary and prose about it — neither is an import
edge and neither belongs in this diagram.

### Dependency Rules

- **Interfaces layer** → imports Application, Use-Case *and* the shared Domain
  leaves. `internal/cli` and `internal/tui` both import `internal/progress`
  directly (they consume `progress.ProgressUpdate` off the channel), but
  neither imports `internal/fibonacci`: domain types reach them through the
  `orchestration.Calculator`/`Options` aliases — enforced by
  `internal/arch_test.go` for both.
- **Application layer** → imports Use-Case + Domain layers, **plus** the
  Interfaces layer. `internal/app` is the composition root: it imports
  `internal/cli`, `internal/tui` and `internal/ui` in order to wire them, and
  that downward-looking rule does not apply to it. No other package in this
  layer does (`internal/config` imports `ui` for colored usage output and
  nothing else from the Interfaces layer ; `internal/calibration` stopped
  importing it on 2026-09-07 — it reports through the `calibration.Reporter`
  port that `internal/cli` implements).
- **Use-Case layer** → `internal/orchestration` imports exactly
  `internal/apperrors`, `internal/clock`, `internal/fibonacci`,
  `internal/fibonacci/memory` and `internal/progress` — Domain plus the
  `apperrors` and `clock` leaves, never a presentation package.
- **Domain layer** → no imports from outer layers (self-contained).
  `internal/bigfft` imports no internal package at all.
- **Infrastructure** → utility packages with no upward dependencies.
  `internal/apperrors` ships its own byte-formatter (`formatBytesLocal`) instead
  of depending on `internal/format`.

`internal/arch_test.go` fails `go test` on any direct internal import that
its allowlist (`allowedImports`) does not name, on any package the allowlist
does not classify, and on any listed edge that no longer exists — a **test**
gate, not a compile gate: the package
`github.com/agbruneau/Fib/CPU/internal` has `GoFiles = []` and
`XTestGoFiles = [arch_test.go]`, so `go build ./...` compiles none of it and
passes regardless. Since 2026-10-10 (ADR-0014 D4) the allowlist is the exact
graph of [`dependency-graph.md`](architecture/dependency-graph.md); it replaced
six forbidden-import rules (`errors → format`, `tui → fibonacci`,
`orchestration → format` APP-10, `cli → fibonacci` STR-04,
`calibration → ui`/`format` ARC-01, `config → fibonacci`/`bigfft` ARCH-02),
which forbade only what they named. Their rationales stay as comments on the
corresponding allowlist entries. Its package doc comment (the `internal_test` package comment in `internal/arch_test.go`) states the same
chain as this section: `cmd → app → orchestration → fibonacci → bigfft`, with
`config` a sibling of `orchestration` rather than a layer beneath `fibonacci`.

---

<!-- Moved here from README.md on 2026-09-07 (audit DOC-03): the README opened
with eight audit rows and a full request-flow diagram before "Démarrage
rapide". The diagram belongs with the architecture, not in front of the build
instructions. Nothing was cut. -->

## 2bis) The path of one calculation

What happens when you type `./fibcalc -n 1000000 -algo fast`, from `main` to the exit code. The paths
this walk leaves aside (TUI, calibration, `-list`/`-range` streaming, matrix exponentiation) and the detail of each
layer are in the later sections of this document.

```mermaid
flowchart TD
  A["cmd/fibcalc/main.go — run()"] --> B["app.New — ParseConfig: flags, then FIBCALC_*"]
  B --> C{"Calibration profile v5<br/>loaded and valid?"}
  C -->|yes| D["applyProfileThresholds<br/>fills the thresholds left unset"]
  C -->|no| E["ApplyAdaptiveThresholds<br/>calibrated heuristics: 16384/32768, 220K/110K, 1024/2048"]
  D --> F["Application.Run — dispatch<br/>completion · calibrate · tui · calculate"]
  E --> F
  F --> G["runCalculate<br/>--memory-limit guard, timeout, SIGINT/SIGTERM"]
  G --> H["orchestration.ExecuteCalculations<br/>1 calculator direct, errgroup under -algo all"]
  H --> I["FibCalculator.CalculateWithObservers<br/>n ≤ 93 uint64 · FFT cache · non-STW GCController"]
  I --> J["FastDoublingCalculator.CalculateCore<br/>stateCache / pool + ~2.66x interior arena, AdaptiveStrategy"]
  J --> K["ExecuteDoublingLoop (Takahashi)<br/>uint64 prefix, then 2 squarings/bit, 1 mult on final bit"]
  K --> L{"FK.BitLen() above<br/>FFTThreshold (220,000)?"}
  L -->|yes| M["executeTakahashi*StepFFT (lazy pool warm)<br/>Fermat <= 192M words | NTT 3x64b Direct/Compact > 192M"]
  L -->|no| N["executeTakahashi*StepMultiplications<br/>math/big Karatsuba (parallel2 above threshold)"]
  M --> O["takahashiCombine (parallel 2-pass >= 65,536 words)<br/>F(2k-1)=sa+sc ; F(2k+1)=4sa-sc+2(-1)^k ; final bit 1 multiply"]
  N --> O
  O --> K
  K --> P["releaseStateWithResult<br/>zero-copy handoff for heap detachedResult"]
  P --> Q["AnalyzeComparisonResults + CLIResultPresenter<br/>O(1) FormatScientific / FIBC v1 · POSIX exit"]
```

1. **`cmd/fibcalc/main.go` — `run`.** `-V` / `-version` short-circuits everything else
   (`app.HasVersionFlag`). Otherwise `app.New` builds the application; it only fails while parsing or
   validating the configuration, so its error maps to code 4 (`ExitErrorConfig`) — except `--help`, which is 0.
2. **`internal/app/app.go` — `New`.** `config.ParseConfig` reads the flags, then the `FIBCALC_*` variables
   for those absent from the command line. The three thresholds are resolved right after: a valid v5 calibration
   profile fills the ones you did not set; failing that,
   `config.ApplyAdaptiveThresholds` applies the calibrated heuristics (`Parallelism`: `16,384`/`32,768`,
   `FFT`: `220,000` 64-bit / `110,000` 32-bit, `Strassen`: `1,024`/`2,048`, `PERF-05`/`PERF-14`).
3. **`Run` — dispatch.** `-completion`, `-calibrate`, `-auto-calibrate` and `-tui` each go elsewhere;
   everything else falls into `runCalculate`.
4. **`internal/app/calculate.go` — `runCalculate`.** `-list` / `-range` branch to
   streaming list/range execution (`runList`, $O(B)$ RAM over rolling buffers). Otherwise: the
   `--memory-limit` budget check (`K`/`M`/`G`/`T`), `context.WithTimeout(-timeout)`, and
   `signal.NotifyContext(SIGINT, SIGTERM)`.
5. **`executeCalculations`.** `orchestration.GetCalculatorsToRun("fast", factory)` returns one calculator;
   `all` returns three (four under `-tags gmp`), sorted by name. The configuration's thresholds and GC mode
   become a `fibonacci.Options` here, the only vehicle of settings to the lower layers.
6. **`internal/orchestration/orchestrator.go` — `ExecuteCalculations`.** One goroutine drains the progress
   channel. A single calculator takes a direct path; several go through `errgroup`, where the failure of
   one cancels the others through the shared context.
7. **`internal/fibonacci/calculator.go` — `CalculateWithObservers`.** `n ≤ 93`: pure `uint64` iterative
   addition (`calculateSmall`, 0 intermediate allocs, `PERF-11`). Beyond that: defence-in-depth memory guard,
   FFT cache configured, then execution under `GCController` (`PERF-01`) — reads non-STW `runtime/metrics`,
   sets a safe `GOMEMLIMIT` floor (`>= 2 × EstimateMemoryUsage(n)`) without overwriting an explicit user limit,
   switches off GOGC for `n ≥ 1,000,000` in `auto` mode, and restores on exit without forcing `runtime.GC()`
   unless in `aggressive` mode (`ADR-0015 D5`). `bigfft` pool warming happens **lazily** only when FFT is
   actually entered (`PERF-07`), and `FibCalculator.Calculate` skips allocating `ProgressSubject` when
   `progressChan == nil`.
8. **`fastdoubling.go` — `CalculateCore`.** Borrows a `CalculationState` and its `~2.66×` interior arena
   (`stateCache`, shared with `FFTBasedCalculator`, `ADR-0016 D2`), picks `AdaptiveStrategy`, and starts the loop.
9. **`doubling_framework.go` — `ExecuteDoublingLoop`.** `reserveLargeWordCapForN(n)` installs a scoped 64-bit
   large-word hint, `advanceUint64Prefix` consumes leading MSB bits in `uint64` registers (`PERF-08`), then
   `executeDoublingLoopTakahashi` runs **Takahashi's 2-squaring recurrence** (`PERF-09`, `ADR-0015 D2 (a)`)
   with 2-pass parallel `takahashiCombine` (`ADR-0017`): 2 squarings per interior bit, and 1 multiplication on
   the final bit `i == 0` for both even and odd `n` (written directly into heap-allocated `s.detachedResult`).
10. **`strategy.go` — `AdaptiveStrategy.executeTakahashiStep` / `executeTakahashiFinalStep`.** Tests
    `FK.BitLen() > FFTThreshold` (`220,000` bits by default, `PERF-14`). At `-n 1000000`, the final step sees
    `F(500,000)` (`347,121` bits > `220,000`) and executes `executeTakahashiFinalStepFFT` (Fermat FFT up to
    `192M` words; above `192M` words, clean teardown + 3-prime 64-bit 5-smooth 4-step NTT in Direct or Compact
    mode, `ADR-0017`).
11. **Return.** `releaseStateWithResult` hands off `s.detachedResult` zero-copy (or deep-copies any arena-aliased
    result) before returning the state to `stateCache` / pool. `AnalyzeComparisonResults` verifies cross-algorithm parity (code 3 on mismatch) and
    presents via `cli.CLIResultPresenter` (`--details`, `-c`, `-v` and `-format sci` use $O(1)$
    `orchestration.FormatScientific` → `bigfft.FormatScientific` with half-to-even rounding and zero
    base-10 conversion; `-format bin` emits canonical `"FIBC"` v1 frames via `internal/fibc`; `-o`
    writes atomically via a temporary file and rename).

---

## 3) Directory Structure

> **Figure — [`architecture/dependency-graph.md`](architecture/dependency-graph.md).**
> The tree below says *where the files are*; the figure says *who calls whom*.
> Read them together: every node of the figure is a directory of the `internal/` list
> below, and a package with no outgoing edge is a leaf there.

### Top-level tree (annotated)

```text
.
├── cmd/
│   ├── fibcalc/                 # Main application entrypoint (+ default.pgo)
│   └── generate-golden/         # Golden-data generator for tests
├── internal/                    # top-level packages (run `make stats` for the authoritative count)
├── test/
│   └── e2e/                     # End-to-end CLI tests
├── docs/                        # Architecture, algorithm, build, test, perf docs
│   ├── architecture/            # C4 diagrams, flow diagrams, patterns, README
│   └── algorithms/              # Algorithm deep-dive documents
├── .env.example                 # Supported FIBCALC_* env variables
├── .golangci.yml                # Linter configuration
├── go.mod                       # Module + direct dependencies
├── Makefile                     # Build/test/lint/PGO/cross-compile workflows
├── README.md                    # Product and usage overview
├── CONTRIBUTING.md              # Development guidelines
└── CHANGELOG.md                 # Version history
```

### `internal/` package map

```text
internal/
├── app/                         # Lifecycle, mode dispatch, version, -o dedup, DI via WithFactory()
├── bigfft/                      # Hybrid FFT (Fermat <=192M words + 3-prime 64-bit 5-smooth NTT >192M) & O(1) sci
│   ├── fft.go                   # Public API: Mul, MulTo, Sqr, SqrTo
│   ├── fft_core.go              # Core FFT algorithm
│   ├── fft_recursion.go         # Recursive FFT decomposition, zero-escape reconstructRange
│   ├── fft_poly.go              # Polynomial ops, parallel normalizeInvTransform, negacyclic bump FFT
│   ├── fft_cache.go             # FFT transform cache (maphash keyed, byte-bounded LRU)
│   ├── ntt_primes.go            # 3-prime 64-bit RNS primes (Goldilocks/Solinas/Montgomery) & 5-smooth lengths (ADR-0017)
│   ├── ntt_kernels_ref.go, ntt_kernels_generic.go # Strip-mined L2-fused radix butterflies & portable dispatch
│   ├── ntt_dispatch_amd64.go, ntt_kernels_amd64.s # Runtime BMI2/ADX dispatch + 20 ASM NTT/Garner kernels (0 zmm, ADR-0018)
│   ├── ntt_dispatch_arm64.go, ntt_kernels_arm64.s # Baseline ARMv8 dispatch + 20 ASM NTT/Garner kernels (ADR-0018)
│   ├── ntt_4step.go             # 4-step strip-mined L2-fused NTT orchestration
│   ├── ntt_words_64.go, ntt_words_32.go # Zero-unsafe portable big.Word <-> uint64 conversion
│   ├── ntt_3p64.go              # SqrNTTTo/MulNTTFinalTo (Direct & Compact Karatsuba), 2-pass parallel Garner 192b
│   ├── scientific.go            # FormatScientific & AppendScientificWords (O(1), 1..34 digits, half-to-even, zero float64)
│   ├── memory_est.go            # Exact pool memory estimates via GetFFTParams/valueSize
│   ├── fermat.go                # Fermat ring arithmetic Z/(2^k+1) + recursive negacyclic FFT
│   ├── pool.go, pool_warming.go # Size-class pools, largeWordPools, PurgeLargeWordPools, monotone pre-warming
│   ├── allocator.go, bump.go    # Allocators, AllocUnsafe, DiscardBumpAllocator, SA6002-clean *[]fermat bump pool
│   ├── arith_amd64.go, .s       # native baseline x86-64 kernels (amd64 && !purego, 0 unsafe, 0 go:linkname)
│   ├── arith_arm64.go, .s       # native baseline ARMv8 9-kernel parity (arm64 && !purego, ADR-0018)
│   ├── arith_purego.go          # pure-Go math/bits fallback ((!amd64 && !arm64) || purego, EVAL-21)
│   └── arith.go                 # Word alias + AddVV/SubVV/AddMulVVW test-oracle wrappers
├── calibration/                 # Threshold benchmarking (warm-up + 3-trial median) + v5 profile
├── cli/                         # CLI output/presenter/spinner, O(1) --details, 256 KiB bufio, TitanCert v1.1/v1.2, stderr progress
│   └── completion/              # Shell completion generators (bash/zsh/fish/powershell)
├── clock/                       # High-resolution interval timing (GetSystemTimePreciseAsFileTime on Windows, 0 unsafe)
├── config/                      # Flag parsing, env override, calibrated adaptive thresholds
├── apperrors/                   # Typed app errors + exit code handling
├── fibc/                        # Leaf: canonical "FIBC" v1 & "LUCC" v1 binary codec, Merkle RFC 6962, sci61 (0 unsafe)
├── fibonacci/                   # Core Fibonacci/Lucas algorithms + framework/strategy/factory + list.go + scientific.go relay
│   ├── fibmath/                 # Size of F(n): GrowthFactor, BitsFor
│   └── memory/                  # ~2.66x arena, non-STW GC control, piecewise memory budget (nttBudgetKneeBytes)
├── format/                      # Duration/number/progress ETA formatting
├── metrics/                     # Zero-alloc L1-tiled indicators
├── oracle/                      # Leaf: TitanCert v1/v1.1/v1.2 cryptographic oracle, Lucas/Pell, Ed25519 & CompareCerts (0 unsafe)
├── orchestration/               # Concurrent execution, analysis, list.go, scientific.go relay
├── progress/                    # Observer pattern (subject/observers/update model)
├── testutil/                    # Shared test helpers
├── tui/                         # Bubble Tea interactive dashboard (non-STW runtime/metrics)
└── ui/                          # Themes/colors/NO_COLOR behavior
```

---

## 4) Core Packages (Responsibilities, Key Types, Interfaces)

> **Figure — [`architecture/component-diagram.md`](architecture/component-diagram.md).**
> The package cards below name the types; the figure shows their **signatures, fields
> and collaborations** — `FibCalculator` aggregates a `CoreCalculator` instead of
> implementing it, `DoublingFramework` receives a `ProgressCallback` and never a
> `*ProgressSubject`, the `TransformCache` is read only from `Mul`/`Sqr` and matrix
> bulk FFT helpers. Mind the kind of arrow: it is a `classDiagram`, its edges are
> class relations, **not** package imports (those are in [§2](#2-high-level-architecture-clean-architecture)).

## `internal/app`
- **Responsibility:** startup + runtime mode orchestration (completion, calibration, TUI, normal calculation), plus `-o` formatted-string deduplication (`capturingCLIResultPresenter`, `PERF-12`).
- **Key types/functions:** `Application`, `New`, `Run`, `runCalculate`, `runList`, `runTUI`, `runCalibration`, `runAutoCalibrationIfEnabled`.
- **DI support:** `AppOption` functional options, `WithFactory()` for injecting a custom `CalculatorRegistry` — consumer-defined (`orchestration.CalculatorSource` plus `GetAll`) ; `fibonacci.DefaultFactory` satisfies it.
- **Logging:** `--log-level` (or `FIBCALC_LOG_LEVEL`) builds one `*slog.Logger` on stderr (`internal/app/logging.go`, JSON without timestamps under `--machine`) and injects it through `fibonacci.Options.Logger` and `bigfft.SetTransformCacheLogger`. `off`, the default, injects nothing ; the domain falls back to `slog.DiscardHandler`.
- **Lifecycle flow:** `New()` → parse config → load v5 calibration profile (or apply adaptive thresholds) → `Run()` → mode dispatch.

## `internal/config`
- **Responsibility:** parse CLI flags, validate configuration, apply `FIBCALC_` env overrides, apply calibrated adaptive thresholds (`PERF-05`, `PERF-14`).
- **Key types:** `AppConfig` (42 fields: 36 runtime/config/crypto parameters + 6 `*Explicit` markers — `internal/config/config.go`), `HardwareHeuristic` / `SIMDKind` (CPU class for calibration profile invalidation keys).
- **Key functions:** `ParseConfig`, `ApplyAdaptiveThresholds`, `DetectHardwareHeuristic`, `EstimateOptimalParallelThreshold` (`0`/`16384`/`32768`), `EstimateOptimalFFTThreshold` (`220,000` 64-bit / `110,000` 32-bit), `EstimateOptimalStrassenThreshold` (`1024`/`2048`).
- **Precedence chain:** CLI flags > env vars (`applyEnvOverrides`) > valid v5 cached calibration profile > calibrated hardware heuristics > static defaults.

## `internal/calibration`
- **Responsibility:** full/quick calibration (untimed warm-up + 3-trial interleaved median + `Confidence = 0.33` for partial sweeps, `PERF-14`), adaptive threshold candidate generation, micro-benchmarks, v5 profile file persistence (`CurrentProfileVersion = 5`, `ADR-0015 D6`).
- **Key types:** `CalibrationProfile`, `CalibrationOptions`, `MicroBenchmark`, `ThresholdResults` (per-pass rows use `calibrationResult`), and the `Reporter` port (`Notice`, `Warning`, `Error`, `Summary` ; `NopReporter` by default).
- **Key functions:** `RunCalibration`, `AutoCalibrate`, `AutoCalibrateWithProfile`, `LoadCachedCalibration`, `LoadOrCreateProfile`, `SaveProfile`, `(*MicroBenchmark).RunQuick`, `GenerateParallelThresholds` (widened to `65536`), `GenerateFFTThresholds` (bracketing `220,000`), `GenerateQuickStrassenThresholds` (`768..4096`).
- **Three-tier calibration:** (1) cached v5 profile → (2) quick micro-benchmarks (`FastStrategy`, 400 ms cap) → (3) full benchmark with adaptive threshold search (`CompleteStrategy`). Tier detail: [CALIBRATION.md](CALIBRATION.md#auto-calibration).

## `internal/orchestration`
- **Responsibility:** execute calculators concurrently, collect durations/errors/results, compare consistency, present summary, stream lists/ranges (`list.go`), and re-export `FormatScientific` / `AppendScientificWords` from `fibonacci` (`internal/orchestration/scientific.go`, preserving the Clean Architecture layer boundaries).
- **Key types:** `CalculationResult`, `PresentationOptions`, `ProgressAggregator`.
- **Key interfaces:**
  - `CalculatorSource` — `List` / `Get`, the two lookups `--algo` resolution needs ; defined here, on the consumer side, so `fibonacci` exports no registry interface
  - `ProgressReporter` — displays progress (implemented by `TUIProgressReporter`, `NullProgressReporter`, and the `ProgressReporterFunc` adapter wrapping `cli.DisplayProgress` for the CLI)
  - `ResultPresenter` — formats results (implemented by `CLIResultPresenter`, `TUIResultPresenter`)
  - `ErrorHandler` — maps errors to exit codes
- **Concurrency model:** single-calculator fast path (no errgroup overhead) vs multi-calculator errgroup fan-out.

## `internal/fibonacci`
- **Responsibility:** domain algorithms, strategy selection, factory/registry, pooled state, framework loops, streaming list/range computation (`list.go`), and `FormatScientific` / `AppendScientificWords` relay (`internal/fibonacci/scientific.go`).
- **Key interfaces (layered by scope):**
  - `Calculator` (public) — full calculation with context, progress channel, options
  - `CoreCalculator` (exported extension point) — pure algorithm computation with callback-based progress
  - no registry interface of its own : `DefaultFactory` is consumed through `orchestration.CalculatorSource` and `app.CalculatorRegistry`, both defined by their consumers
  - `Multiplier` (narrow ISP) — multiply/square only
  - `DoublingStepExecutor` (wide) — extends `Multiplier` with `ExecuteStep` and `ExecuteFinalStep` (`PERF-08`); internal `takahashiStepExecutor` extension powers Takahashi 2-squaring (`PERF-09`)
- **Key types:**
  - `FibCalculator` (decorator) — wraps `CoreCalculator` with GC control, FFT cache config, pure-`uint64` small-N fast path (`n <= 93`), and nil-channel observer fast path (lazy FFT pool warming moved to actual `bigfft` entry points, `PERF-07`)
  - `FastDoublingCalculator` — Takahashi 2-squaring Fast Doubling with `uint64` prefix, 1-multiply final bit, and `stateCache` (GC-immune slot, arenas ≤ 4M words)
  - `MatrixExponentiationCalculator` — Matrix exponentiation with endpoint optimizations, `knownFibDet` 2-squaring on `Q^(2^i)`, `isFibSymMatrix` 3-product symmetric multiply (`ADR-0016`), Strassen-Winograd `P1=0` skip fallback, `localFFTCache` intra-op FFT sharing, `(ParallelFFTThreshold, ParallelFFTMaxBits]` guard, and zero-escape pre-allocated task arrays (`PERF-08`, `PERF-10`)
  - `FFTBasedCalculator` — Takahashi FFT-only doubling sharing `stateCache` and parallelism parity with `FastDoublingCalculator` (`PERF-07`, `PERF-09`)
  - `Options` — comprehensive configuration (thresholds, FFT cache, GC mode, memory limit, `Logger`)
  - `CalculationState` — pooled 5-variable state (`FK, FK1, T1-T3`), `~2.66×` interior arena (`ADR-0016 D2`), reusable FFT bump allocator, `targetN`, heap-allocated `detachedResult`, and `fftWarmed`/`nttEntered` lifecycle flags
  - `DefaultFactory` — thread-safe factory with lazy creation, double-check locking, caching

### `internal/fibonacci/memory`
- **Responsibility:** memory management during large computations.
- **Key types/functions:**
  - `CalculationArena` — contiguous bump-style arena (`~2.66 * wordsNeeded`, interior slots `w/2 + w/32 + 512`, `ADR-0016 D2`) with zero-copy `detachedResult` handoff and `releaseArenaBeforeGiantFinal` teardown before giant NTT products (`ADR-0017 D3`)
  - `GCController` (`auto`/`aggressive`/`disabled`) — reads non-STW `runtime/metrics` (`PERF-01`), disables GOGC for `N >= 1M`, installs an overflow-safe `GOMEMLIMIT` floor (`max(3*sysBytes, 2*EstimateMemoryUsage(n).TotalBytes)`) while leaving explicit user `GOMEMLIMIT` untouched, and restricts synchronous `runtime.GC()` on exit to `GCModeAggressive` (`ADR-0015 D5`, `ADR-0016 D2`)
  - `EstimateMemoryUsage` (2-regime sequential monotone model with knee `NTTBudgetKneeBytes = 1536 MiB` [`~F(18.56B)`] and `4×` asymptotic slope bounding Compact mode: `15.81 GiB` @ `10B`, `28.26 GiB` @ `50B`, `37.51 GiB` @ `100B` [intentionally below Direct `40.39 GiB`], `ADR-0017 D4`), `ParseMemoryLimit`, `FormatMemoryEstimate`

### `internal/fibonacci/fibmath`
- **Responsibility:** the three facts about the size of F(n) that used to be duplicated across `fibonacci`, `fibonacci/memory` and `config` : `GrowthFactor` (log₂ φ), `MaxUint64Index` (93) and `BitsFor(n)`.
- **Imports:** no internal package ; imported by `fibonacci` and `fibonacci/memory`. `bigfft` keeps its own literal on purpose — the kernel imports nothing internal.

## `internal/progress`
- **Responsibility:** Observer pattern for progress updates, decoupled from fibonacci package.
- **Key types/interfaces:** `ProgressObserver` (interface), `ProgressSubject` (observable with `Register`, `Freeze`, `ObserverCount`), `ProgressUpdate` (DTO), `ProgressCallback` (functional type).
- **Implementations:** `ChannelObserver`, `LoggingObserver`, `NoOpObserver`.
- **Optimization:** `Freeze()` creates a lock-free snapshot to avoid lock acquisition in hot computation loops; `FibCalculator.Calculate` skips constructing `ProgressSubject` altogether when `progressChan == nil` (`PERF-07`).

## `internal/bigfft`
- **Responsibility:** hybrid multiplication/squaring (recursive Schönhage–Strassen Fermat FFT up to `192M` words + 3-prime 64-bit `5-smooth` 4-step Strip-Mined L2-Fused NTT above `192M` words, `ADR-0017`) and $O(1)$ canonical scientific formatting (`scientific.go`) for `big.Int`.
- **Key APIs:** `Mul`, `MulTo`, `Sqr`, `SqrTo`, `SqrNTTTo`, `MulNTTFinalTo`, `NTTThresholdWords`, `SetNTTThresholdWords`, `DiscardBumpAllocator`, `PurgeLargeWordPools`, `ReserveLargeWordCap`, `FormatScientific`, `AppendScientificWords`.
- **Subsystems:**
  - Recursive Fermat ring arithmetic (`Z/(2^k+1)`) with negacyclic FFT recursion above `704` words (`defaultFermatRecursiveFFTThreshold` / `defaultFermatRecursiveFFTSqrThreshold`, `fermat.go`) and `smallMulThreshold` (30 words) schoolbook cutover
  - 3-prime 64-bit `5-smooth` 4-step Strip-Mined L2-Fused NTT (`> 192M` words, `ADR-0017`: Goldilocks $P_1$, Solinas $P_2$, Montgomery $P_3$, parallel 2-pass in-place Garner 192-bit CRT, Direct and Compact 1-level Karatsuba final modes, `0 unsafe`)
  - Cooley–Tukey radix-2 FFT recursion with zero-escape `reconstructRange` (`PERF-02`) and parallel in-place `normalizeInvTransform` (`PERF-04`)
  - `hash/maphash`-keyed domain-separated (`REV-14`) byte-bounded LRU transform cache (`PERF-04`, `ADR-0016 D5`)
  - Size-class object pools + 64-bit `largeWordPools` (20 quarter-octave classes) with `PurgeLargeWordPools` and mutex + monotone `warmedMaxN` barrier (`PERF-02`, `ADR-0016 D1`, `ADR-0017 D3`)
  - Exact bump allocator (`EstimateBumpCapacity` supporting `k=16`, `AllocUnsafe`, `DiscardBumpAllocator`, SA6002-clean `*[]fermat` pool, `PERF-02`)
  - Zero-`unsafe`, zero-`go:linkname` vector arithmetic and NTT/Garner assembly kernels (`arith_amd64.s` + runtime BMI2/ADX `ntt_kernels_amd64.s` [`0 zmm`] on `amd64 && !purego`; `arith_arm64.s` + `ntt_kernels_arm64.s` on `arm64 && !purego`; portable `math/bits` `arith_purego.go` + `ntt_kernels_generic.go` on `(!amd64 && !arm64) || purego`, `ADR-0018`)

## `internal/cli`
- **Responsibility:** terminal UX for non-TUI mode (progress, table/result output, `O(1)` `--details`, deduplicated `-o` export over 256 KiB `bufio`, `PERF-12`).
- **Key components:** `CLIResultPresenter` (also satisfies `orchestration.ErrorHandler`), `WriteCalculationStatus`, `CalibrationReporter`, `progressLine`, `DisplayProgress`, `WriteDisplayResult` / `DisplayResultWithFormatted`, `DisplayQuietResult` / `DisplayQuietResultWithFormatted`, `WriteResultToFile` / `WriteFormattedResultToFile`, `PrintExecutionConfig`, `PrintExecutionMode`.
- **Not here:** shell completion. It lives in the leaf subpackage `internal/cli/completion` (`Generate`), and `internal/cli` does **not** import it — `internal/app` does, from `runCompletion` (`internal/app/app.go`).

## `internal/tui`
- **Responsibility:** Bubble Tea Elm-style dashboard (`Model-Update-View`) for interactive execution.
- **Sub-models:** Header (title, version, elapsed), Chart (progress bar, ETA, sparklines), Metrics (memory, heap, GC, goroutines — sampled every 500 ms via non-STW `runtime/metrics` since `PERF-06`), Logs (scrollable viewport), Footer (keymap, status).
- **Integration:** `TUIProgressReporter` and `TUIResultPresenter` implement orchestration interfaces.
- **Theme:** Orange-dominant dark palette with lipgloss rounded borders.

## `internal/apperrors`
- **Responsibility:** typed errors, wrappers, exit code mapping — and nothing user-facing.
- **Key types:** `ConfigError`, `CalculationError`, `MemoryError` (timeout/cancellation are classified via `errors.Is` on context sentinels, not dedicated types — OVR-07).
- **Key helpers:** `NewConfigError`, `WrapCalculationError`, `ExitCodeFor` (pure `error → int` ; the message lives in `cli.WriteCalculationStatus`).

## `internal/metrics`, `internal/format`, `internal/ui`, `internal/testutil`, `internal/clock`
- **Responsibility:** zero-allocation `digitalRoot` (mod 9 via `wordBaseMod9`: `4` on 32-bit, `7` on 64-bit) and CRT `lastNDigits` indicators (`PERF-03`), telemetry formatting, theming/color controls (`NO_COLOR` support), test helpers, and the high-resolution interval clock (`internal/clock`: typed `GetSystemTimePreciseAsFileTime` on Windows, `100 ns`, `0 unsafe`). Host CPU/memory sampling is inlined in `internal/tui`.

---

## 5) Design Patterns

> **Authoritative inventory — [`architecture/patterns/design-patterns.md`](architecture/patterns/design-patterns.md).**
> One inventory is kept, and it is there: **16 patterns** and **5 engineering
> mechanisms**, one row each, with the reason and the implementation site.
> This document keeps no copy — that duplication is precisely what had made the two
> lists diverge (14 entries here, 11 there, different sets) before 2026-09-04.
>
> **Figure — [`architecture/patterns/interface-hierarchy.md`](architecture/patterns/interface-hierarchy.md):**
> the interfaces these patterns involve (`Calculator`, `CoreCalculator`,
> `Multiplier`/`DoublingStepExecutor`, `ProgressObserver`, `ProgressReporter`,
> `ResultPresenter`, `ErrorHandler`, `tempAllocator`) and their implementations.

Five of them carry the reading of the following sections; remembering them is enough to
follow §§6–8:

- **Decorator** — `FibCalculator` wraps a `CoreCalculator`. It holds the N ≤ 93 fast
  path, GC control, the FFT cache configuration and pool pre-warming; the algorithm cores
  know nothing of them ([§6 step 7](#6-data-flow-cli-input-to-final-result)).
- **Strategy** — `AdaptiveStrategy` (FFT threshold test) or `FFTOnlyStrategy` (no test)
  chooses the **multiplication engine**; the **parallelism** choice stays with the loop,
  which computes it before calling `ExecuteStep` and passes it as `inParallel`
  ([§7](#strategy-system), and step 8 of [§6](#6-data-flow-cli-input-to-final-result)).
- **Framework / Template Method** — `DoublingFramework` and `MatrixFramework` own the loop
  over the bits, progress reporting and context checks.
- **Observer** — `progress.ProgressSubject`, and its lock-free snapshot `Freeze()`, carry
  progress up to the CLI or the TUI ([§6](#progress-propagation-flow)).
- **Factory + Registry** — `DefaultFactory` builds and caches the calculators. It is the
  documented extension point: adding an algorithm means `Register` on a factory obtained
  from `NewDefaultFactory()`. A calculator that exists only under a build tag appends to
  `taggedRegistrations` from its `init()`: that is how `-algo gmp` works with `-tags gmp`
  ([§12](#gmp-build-tag)).

---

## 6) Data Flow (CLI input to final result)

The figure below is the authoritative drawing of the full path, from `main.go` to the exit
code: seven subgraphs, the branches and their priority order. **The ten steps that follow
are its legend** — each names the subgraph and boxes it comments, and adds what a
`flowchart` does not carry: signatures, values and reasons. A reader in a hurry who only
wants the trajectory in one sentence finds it in the [README](../README.md).

```mermaid
flowchart LR
    subgraph Entry["Entry Point"]
        A1[main.go] --> A2[app.New]
    end

    subgraph Config["Configuration Resolution (all inside app.New, BEFORE any dispatch)"]
        A2 --> C1[ParseConfig]
        C1 --> C2["LoadCachedCalibration<br/>(unconditional)"]
        C2 --> C3{Profile loaded AND Validate ok?}
        C3 -->|Yes| C4["applyProfileThresholds<br/>fills ONLY the thresholds left non-explicit —<br/>a --threshold / --fft-threshold /<br/>--strassen-threshold or FIBCALC_* value<br/>survives (audit M-03, 2026-09)"]
        C3 -->|No| C5[ApplyAdaptiveThresholds]
        C4 --> A3[app.Run]
        C5 --> A3
    end

    subgraph Dispatch["Mode Dispatch (Application.Run, priority order)"]
        A3 --> B1{Completion?}
        B1 -->|Yes| B1a[Generate Shell Completion]
        B1 -->|No| B2{Calibrate?}
        B2 -->|Yes| B2a[Run Full Calibration]
        B2 -->|No| B3{Auto-calibrate?}
        B3 -->|Yes| B3a["Quick Calibration<br/>(then falls through)"]
        B3 -->|No| B4{TUI mode?}
        B3a --> B4
        B4 -->|Yes| B4a[Launch TUI]
        B4 -->|No| B5[CLI Mode: runCalculate]
    end

    subgraph Calc["Calculation Pipeline"]
        B5 --> D1["GetCalculatorsToRun<br/>(app/calculate.go:executeCalculations)"]
        D1 --> C6["Build fibonacci.Options<br/>(app/calculate.go:executeCalculations, after selection)"]
        C6 --> D2{Single calculator?}
        D2 -->|Yes| D3[Direct Calculate]
        D2 -->|No| D4[errgroup Parallel Execute]
        D3 --> D5[Result]
        D4 --> D5
    end

    subgraph Progress["Progress Reporting"]
        E0["reporter goroutine started FIRST<br/>(before any Calculate)"] --> E0a{--quiet?}
        E0a -->|Yes| E0b[NullProgressReporter<br/>drains and discards]
        E0a -->|No| E1[ProgressReporterFunc<br/>wrapping cli.DisplayProgress]
        D3 -.->|ChannelObserver to progressChan| E1
        D4 -.->|ChannelObserver to progressChan| E1
        E1 --> E2[Spinner + Progress Bar + ETA]
    end

    subgraph ErrorHandling["Error Handling (exit codes by origin)"]
        G1{"ExitCodeFor<br/>(first non-Canceled error)"}
        G1 -->|DeadlineExceeded| G2[Exit 2]
        G1 -->|context.Canceled| G5[Exit 130]
        G1 -->|other| G6[Exit 1]
        G3[Exit 3 — result mismatch]
        G4["Exit 4 — config / memory budget<br/>(app.New via ParseConfig; app/calculate.go:validateMemoryBudget;<br/>app.go:runCompletion; app/list.go:runList)<br/>never derived from a calculation result"]
    end

    subgraph Output["Result Presentation (app.present)"]
        D5 --> F1{--quiet AND at least one success?}
        F1 -->|Yes| F1a{HasResultMismatch?}
        F1a -->|Yes| G3
        F1a -->|No| F1b[DisplayQuietResult]
        F1 -->|No| F2["AnalyzeComparisonResults<br/>with CLIResultPresenter<br/>(single OR multiple calculators)"]
        F2 --> F2a[PresentComparisonTable]
        F2a --> F2b{successCount == 0?}
        F2b -->|Yes| G1
        F2b -->|No| F2c{HasResultMismatch?}
        F2c -->|Yes| G3
        F2c -->|No| F3[PresentResult on fastest success]
        F3 --> F5[Formatted Output to stdout]
        F1b --> F5
        F5 --> F6{-o set AND exit 0?}
        F6 -->|Yes| F7[WriteResultToFile]
    end

    style Entry fill:#e1f5fe
    style Dispatch fill:#f3e5f5
    style Config fill:#fff3e0
    style Calc fill:#e8f5e9
    style Progress fill:#fce4ec
    style Output fill:#e0f2f1
    style ErrorHandling fill:#ffebee
```

### Complete Execution Flow

**1. ENTRY POINT** — *figure: "Entry Point", `main.go → app.New`.*
`cmd/fibcalc/main.go` → `run(args, stdout, stderr)`. The version flag is handled before
anything else (`HasVersionFlag` → `PrintVersion` → exit), then `app.New(args, stderr)`
builds the `Application`.

**2. CONFIG RESOLUTION** — *figure: "Configuration Resolution", box `ParseConfig`.*
`config.ParseConfig(name, args, errWriter, availableAlgos)`: flag parsing
(`flag.NewFlagSet` with `ContinueOnError`), `applyEnvOverrides()` for the `FIBCALC_*`
variables, algorithm normalization (`strings.ToLower`), then
`config.Validate(availableAlgos)` for the semantic checks.

**3. THRESHOLD RESOLUTION** — *figure: "Configuration Resolution", from `LoadCachedCalibration`
to the `Profile loaded AND Validate ok?` diamond, then `applyProfileThresholds` (yes) or
`ApplyAdaptiveThresholds` (no).*
This step only fills what step 2 left to the tool.
`calibration.LoadCachedCalibration(cfg, profilePath)` runs **unconditionally**; if the
profile is valid and the configuration still passes `Validate`, it fills each of
`Threshold` / `FFTThreshold` / `StrassenThreshold` whose `*Explicit` marker is false — a
value that came from a flag or a `FIBCALC_*` variable is never overridden (audit M-03).
Otherwise `config.ApplyAdaptiveThresholds(cfg)` takes over with
`EstimateOptimalParallelThreshold()`, `EstimateOptimalFFTThreshold()` and
`EstimateOptimalStrassenThreshold()`, all three derived from the CPU. The full cascade is
in [§8](#configuration-cascade), its figure in
[`flows/config-flow.md`](architecture/flows/config-flow.md).

**4. MODE DISPATCH** — *figure: "Mode Dispatch", the column of diamonds `Completion?` →
`Calibrate?` → `Auto-calibrate?` → `TUI mode?`, and the default `CLI Mode: runCalculate`.*
`Application.Run` tests, in order: completion mode (`completion.Generate` → exit),
calibration mode (`calibration.RunCalibration` → exit), auto-calibration
(`calibration.AutoCalibrate` updates `cfg` **and the branch falls through** to what
follows), TUI mode (`tui.Run(ctx, calculators, cfg, version, errOut, logger)`), and by
default CLI mode (`runCalculate(ctx, out)`).

**5. LIFECYCLE SETUP** — *not in the figure; only the error exits it can produce are, in
the box `Exit 4 — config / memory budget`.* For CLI and TUI modes: branch to
streaming list/range mode under `-list`/`-range`; memory-budget validation when `--memory-limit` is
set; `context.WithTimeout(cfg.Timeout)` for the deadline;
`signal.NotifyContext(SIGINT, SIGTERM)` for cancellation.

**6. CALCULATOR SELECTION** — *figure: "Calculation Pipeline", box `GetCalculatorsToRun`.*
`orchestration.GetCalculatorsToRun(algo, factory)`: `algo="all"` goes through
`factory.List()` then one `factory.Get(k)` per key; a named algorithm makes a single
`factory.Get(algo)`.

**7. CONCURRENT EXECUTION** — *figure: "Calculation Pipeline", from `Build fibonacci.Options`
to the `Single calculator?` diamond and its two branches down to `Result`; "Progress
Reporting", `reporter goroutine started FIRST` and its `--quiet?` branch.*
`orchestration.ExecuteCalculations(ctx, ExecutionConfig{…})`:

- progress channel `make(chan, numCalcs * 5)`;
- **the progress goroutine starts before any `Calculate`** (the box
  `reporter goroutine started FIRST` in the figure):
  `reporter.DisplayProgress(wg, ch, …)`, or `NullProgressReporter` under `--quiet`;
- one calculator → direct call, without the cost of an `errgroup`; several → `errgroup`
  fan-out;
- per calculator: `Calculator.Calculate(ctx, progCh, idx, n, opts)` → creation of the
  `ProgressSubject` and registration of the `ChannelObserver` → `CalculateWithObservers`,
  which runs, in source order, `subject.Freeze(calcIndex)` (lock-free reporter), the
  N ≤ 93 fast path (iterative `uint64` additions), `configureFFTCache(opts, n)` (skipped
  for `GMPCalculator`), then `gcCtrl.WithGC(fn)` — panic-proof monotone GC control, GC off
  for N ≥ 1M in `auto` mode and restored afterwards — wrapping
  `core.CalculateCore(ctx, …)` (FFT pools are warmed lazily on first `bigfft` entry);
- return: `CalculationResult{Name, Result, Duration, Err}`.

**8. ALGORITHM CORE** — *not in this figure: the core is drawn by
[`flows/fastdoubling.md`](architecture/flows/fastdoubling.md).* Inside `CalculateCore`, for Fast
Doubling:

```text
fd.acquireStateForN(n) → CalculationState
  └─ GC-immune cachedState slot first, sync.Pool as fallback;
     ~2.66× interior arena bound to state, reused or grown, then PreSizeFromArena
DoublingFramework(AdaptiveStrategy)
ExecuteDoublingLoop(ctx, reporter, n, opts, state, parallel)
  ├─ reserveLargeWordCapForN(n) (scoped 64-bit largeWordPools hint)
  ├─ advanceUint64Prefix (k <= 92/93 in pure uint64 registers)
  ├─ executeDoublingLoopTakahashi (MSB → LSB on (a, c) = (F(k), F(k-1)))
  │    ├─ shouldParallelizeMultiplicationCached() -> inParallel
  │    ├─ interior bit: executeTakahashiStep (2 squarings: a², c²)
  │    │    ├─ math/big Karatsuba <= 220k bits (executeParallel2)
  │    │    ├─ Fermat FFT <= 192M words (recursive negacyclic > 704 words)
  │    │    └─ NTT 3x64b 5-smooth > 192M words (SqrNTTTo)
  │    ├─ takahashiCombine (fused word-level, parallel 2-pass >= 65,536 words)
  │    └─ final bit (i == 0): executeTakahashiFinalStep (1 multiply -> detachedResult)
  │         └─ Fermat <= 192M words | NTT 3x64b Direct/Compact > 192M words
  └─ ReportStepProgress (closed-form geometric 4^i model)
```

See [§7A](#a-fast-doubling-fastdoublingcalculator).

**9. RESULT ANALYSIS** — *figure: "Result Presentation", from `AnalyzeComparisonResults`
to `PresentResult on fastest success`, through `PresentComparisonTable` and the two
diamonds `successCount == 0?` and `HasResultMismatch?`.*
`orchestration.AnalyzeComparisonResults(results, presOpts, …)` sorts (successes first,
then increasing duration), prints `PresentComparisonTable(results, out)`, compares every
value with every other (`big.Int.Cmp`) — a difference gives `ExitErrorMismatch` (code 3,
the box `Exit 3 — result mismatch`) — and on success calls
`PresentResult(best, n, verbose, details, …)`.

**10. OUTPUT & EXIT** — *figure: "Result Presentation", `Formatted Output to stdout` →
`-o set AND exit 0?` → `WriteResultToFile`; "Error Handling", the `ExitCodeFor` diamond
and the codes it produces.* Optional write to a file (`WriteResultToFile`, only if `-o` is
set **and** the exit code is 0); `DisplayQuietResult` in quiet mode; otherwise error →
exit-code mapping (0, 1, 2, 3, 4, 130), detailed in [§10](#exit-codes).

### TUI mode (figure)

> **Figure — [`architecture/flows/tui-flow.md`](architecture/flows/tui-flow.md).**
> When step 4 switches to `tui.Run`, steps 5 to 10 above are replaced by an Elm cycle:
> `NewModel` → `tea.NewProgram` → `ref.SetProgram(p)`, then the `programRef` bridge turns
> `ProgressReporter`/`ResultPresenter` calls into Bubble Tea messages. The figure carries
> the points one would not guess: the **generation guard** placed as the first
> statement of every labelled handler (a stale message is dropped, which makes `r` —
> restart — safe), the fact that `CalculationCompleteMsg` is returned by the `tea.Cmd`
> itself and does not go through the bridge, and the panel layout by terminal width. The
> sub-models' responsibilities are in [§4 `internal/tui`](#internaltui); usage is in
> [TUI_GUIDE.md](TUI_GUIDE.md).

### Concurrency Model (3 levels)

```text
Level 1: Algorithm-level parallelism
   └─ errgroup fan-out: each calculator runs in its own goroutine
      (single calculator: direct call, no errgroup overhead)

Level 2: Intra-algorithm operation parallelism
   └─ executeParallel2() (Takahashi 2-squaring & GMPCalculator) / executeParallel3() (fallback):
      bounded by getTaskSemaphore() (runtime.GOMAXPROCS(0) tokens, shared with Matrix tasks)
      └─ Controlled by shouldParallelizeMultiplicationCached() / shouldParallelizeMatrix():
         ├─ Enabled when: operand > ParallelThreshold (default 16,384; CLI heuristic 16,384/32,768)
         ├─ Suppressed when: FFT active outside the L3 overlap window
         └─ Re-enabled strictly in: (ParallelFFTThreshold = 1M, ParallelFFTMaxBits = 4M] bits (ADR-0016 D3)

Level 3: FFT / NTT internal parallelism
   └─ bigfft dynamic-depth recursion (max(3, ceil(log2(GOMAXPROCS))), minDeepParallelWords=4096),
      parallelSteal atomic work-stealing butterfly reconstruction, pointwise ops, inverse
      normalization, negacyclic twist/untwist, and 4-step NTT / 2-pass parallel Garner CRT
      └─ Semaphore: runtime.GOMAXPROCS(0) concurrent goroutines max (ADR-0016 D6), acquired
         NON-BLOCKING — a chunk with no free token runs on the caller (deadlock-free
         even under nested negacyclic FFT recursion)
```

### Progress Propagation Flow

```text
FibCalculator.CalculateWithObservers
   └─ reporter := subject.Freeze(calcIndex)   [when progressChan == nil, Calculate skips
       │                                       ProgressSubject allocation altogether (PERF-07)]
       └─ handed to CoreCalculator.CalculateCore as `reporter`
           └─ Core Algorithm calls reporter(float64)
               [per-iteration, throttled by ReportStepProgress to ≥1% change,
                with the first and last bit always reported]
               └─ ChannelObserver.Update → progressChan (buffered, numCalcs*5)
                   └─ ProgressReporter goroutine (started BEFORE the calculators)
                       ├─ CLI: spinner + ETA + progress percentage
                       └─ TUI: TUIProgressReporter → programRef.Send(ProgressMsg)
```

---

## 7) Algorithm Layer

> **Three figures, one per pipeline** — [`flows/fastdoubling.md`](architecture/flows/fastdoubling.md)
> (A), [`flows/matrix.md`](architecture/flows/matrix.md) (B),
> [`flows/fft-pipeline.md`](architecture/flows/fft-pipeline.md) (the `bigfft` engine under
> A and B). **FFT routing** canonical description:
> [`docs/algorithms/FFT.md` § FFT Routing](algorithms/FFT.md#fft-routing).

### A. Fast Doubling (`FastDoublingCalculator`)

- **Complexity:** `O(log n)` operations; total bit complexity `Θ(M(n))` = **$O(n \log n \log \log n)$** with recursive Fermat FFT (`> 704` words, `fermat.go`) up to `192M` words + 3-prime 64-bit 5-smooth 4-step NTT above `192M` words (`ADR-0017`, [FAST_DOUBLING.md § Complexity Analysis](algorithms/FAST_DOUBLING.md#complexity-analysis)).
- **Recurrence (`PERF-08`, `PERF-09`, `ADR-0017`):** pure `uint64` MSB prefix (`advanceUint64Prefix`), then **Takahashi's 2-squaring recurrence** on `(a, c) = (F(k), F(k-1))` with parallel 2-pass `takahashiCombine` (`>= 65,536` words), and **1 multiplication** on the final bit `i == 0` for both parities.
- Uses `DoublingFramework` + `AdaptiveStrategy` (`DefaultFFTThreshold = 220,000` bits, `PERF-14`).
- Employs pooled `CalculationState` + `stateCache` (GC-immune slot, arena & `bump.Cap()` `<= 4M` words) with `~2.66 × wordsNeeded` interior arena (`ADR-0016 D2`) and clean NTT teardown (`DiscardBumpAllocator`, `PurgeLargeWordPools`, `releaseArenaBeforeGiantFinal`, `ADR-0017 D3`).
- **Zero-copy result handoff:** the final `i == 0` step allocates `F(n)` into heap-detached `s.detachedResult`, handed off zero-copy by `releaseStateWithResult` (`extractDetachedOrCopy`; arena-aliased slots still deep-copy).

### B. Matrix Exponentiation (`MatrixExponentiationCalculator`)

- Binary exponentiation of Fibonacci Q-matrix: `[[1,1],[1,0]]^(n-1)` driven by `MatrixFramework` (LSB → MSB).
- **Endpoint optimizations (`PERF-08`):** first set bit swaps `res, p = p, res` in $O(1)$; final bit skips squaring and computes only `res.a = res.a*p.a + res.b*p.c` in 2 multiplications (`multiplyFinalMatrixEntry`).
- **Fibonacci symmetric multiply (`isFibSymMatrix`, `ADR-0016`):** collapses `Q^r * Q^s` to **3 products** (`a1*a2`, `b1*b2`, `d1*d2`); falls back to **Strassen-Winograd** (`DefaultStrassenThreshold = 1,024` bits, skipping `P1 = 0` when `S2 == 0 || S6 == 0`) or classic 8-product multiply for arbitrary matrices.
- **Symmetric squaring (`knownFibDet`, `ADR-0016`):** `squareFibPower` tracks `det(Q^(2^i))` (`-1` for $Q^1$, `+1` for $Q^{2^i}, i \ge 1$) so `squareFibPowerMatrix` computes **2 squarings (`b², d²`)** (`squareTwoMatrixElementsFFT` above FFT threshold), with 3-squaring (`a - d == b`) and 4-product general symmetric fallbacks.
- **Zero-escape pooling, `(1M, 4M]` outer FFT window & `localFFTCache` (`PERF-10`, `ADR-0016`):** fixed `mulTasks`/`sqrTasks`/`fftProds` + `fftBump` on `matrixState` (0 task escapes); `shouldParallelizeMatrix` enforces `(ParallelFFTThreshold = 1M, ParallelFFTMaxBits = 4M]` bits; `localFFTCache` deduplicates intra-op forward transforms while consulting `TransformCachedWithBump` (`512 MiB` cap, `REV-14`) on misses.
- **Zero-copy result return:** steals `res.a` from matrix state.

### C. FFT-Based Doubling (`FFTBasedCalculator`)

- Same `DoublingFramework` and Takahashi 2-squaring loop (`PERF-09`), paired with `FFTOnlyStrategy` (no threshold check).
- Since `v5.1.0` (`PERF-07`), embeds the shared `stateCache` (GC-immune arena + bump slot) and enables `useParallel` via normalized `ParallelThreshold` / `ParallelFFTThreshold`, reaching full feature parity with `FastDoublingCalculator`.

### D. Streaming Lists & Ranges (`-list`, `-range`)
- Computes `0..N`, contiguous ranges `A..B` (single Fast Doubling initialization + rolling 2-buffer in-place binary additions in $O(B)$ RAM), or arbitrary index lists `n1,n2,...` in `none`, `bin` (`"FIBC"` v1 multi-frame stream via `internal/fibc`), or `sci` ($O(1)$) formats. *(The former `--last-digits` / `modular.go` base-10 modular path was removed during the 100% binary `"FIBC"` v1 convergence.)*

### Strategy System

```text
Multiplier (narrow interface)
   ├─ Multiply(z, x, y, opts) → (*big.Int, error)
   ├─ Square(z, x, opts) → (*big.Int, error)
   └─ Name() → string

DoublingStepExecutor (wide interface, extends Multiplier)
   ├─ ExecuteStep(ctx, state, opts, inParallel) → error
   └─ ExecuteFinalStep(ctx, state, nOdd, opts, inParallel) → error   (PERF-08)

takahashiStepExecutor (internal extension implemented by both built-in strategies, PERF-09)
   ├─ executeTakahashiStep(ctx, state, opts, inParallel) → error
   └─ executeTakahashiFinalStep(ctx, state, nOdd, signMinus, opts, inParallel) → error

Implementations:
   ├─ AdaptiveStrategy:  FK.BitLen() > FFTThreshold (220,000) → executeTakahashi*StepFFT (4/3 transforms)
   │                     else → executeTakahashi*StepMultiplications (math/big)
   └─ FFTOnlyStrategy:   unconditionally routes to executeTakahashi*StepFFT (ignores FFTThreshold)
```

### `internal/bigfft` Role
- Provides hybrid multiplication/squaring (recursive Schönhage–Strassen Fermat FFT up to `192M` words + 3-prime 64-bit `5-smooth` 4-step Strip-Mined L2-Fused NTT above `192M` words, `ADR-0017`) and canonical $O(1)$ scientific formatting (`scientific.go`, zero `float64`, zero base-10 conversion):
  - **Hybrid Fermat / 3-prime 64-bit NTT cutover (`ADR-0017 D1–D3`)**: Fermat ring arithmetic (`Z/(2^k+1)`) with negacyclic FFT recursion above `704` words (`fermat.go`) serves `<= 192M` words (`~F(18.56B)`, preserving 100% of `100K..10B` performance). Above `192M` words (`50B`/`100B`), routes to 3-prime 64-bit `5-smooth` ($N = r_0 \cdot 2^k$, $r_0 \in \{1, 3, 5\}$) 4-step Strip-Mined L2-Fused NTT ($P_1 = 2^{64}-2^{32}+1$ Goldilocks, $P_2 = 2^{64}-2^{40}+1$ Solinas, $P_3 = 2^{64}-241\cdot 2^{32}+1$ Montgomery) with parallel 2-pass in-place Garner 192-bit CRT (`ntt_3p64.go`, `0 unsafe`, 32/64-bit portable). Releases `BumpAllocator` (`DiscardBumpAllocator`) and `largeWordPools` (`PurgeLargeWordPools()`) at transition/final product (`releaseArenaBeforeGiantFinal`), with Direct (default / `--memory-limit >= 48G`) and Compact (1-level Karatsuba `N/2` when `0 < --memory-limit < 48 GiB`) final modes.
  - **Zero-escape FFT recursion & parallel inverse normalization** (`reconstructRange`, `normalizeInvTransform`).
  - **Transform caching (`hash/maphash` keyed, domain-separated `REV-14`, byte-bounded LRU)**: consulted by `"matrix"` (`localFFTCache` misses & `smartMultiply`/`smartSquare`), `FFTOnlyStrategy.Multiply`/`Square`, and `calibration/microbench.go`.
  - **Size-class pools + 64-bit `largeWordPools` + exact bump allocator**: monotone mutex-barrier `EnsurePoolsWarmed`, exact `EstimateBumpCapacity`, `AllocUnsafe`, SA6002-clean pointer pools (`ADR-0016 D1`).
  - **Zero-`unsafe` vector arithmetic & NTT/Garner assembly (`ADR-0018`)**: native `amd64` (`arith_amd64.s` + runtime BMI2/ADX `ntt_kernels_amd64.s`, `0 zmm`) and `arm64` (`arith_arm64.s` + `ntt_kernels_arm64.s`) kernels, replaced by pure-Go `math/bits` (`arith_purego.go` + `ntt_kernels_generic.go`) on `(!amd64 && !arm64) || purego`.
- Public API: `Mul`, `MulTo`, `Sqr`, `SqrTo`, `SqrNTTTo`, `MulNTTFinalTo`, `NTTThresholdWords`, `SetNTTThresholdWords`, `DiscardBumpAllocator`, `PurgeLargeWordPools`, `ReserveLargeWordCap`, `FormatScientific`, `AppendScientificWords`.

---

## 8) Integration Patterns

### Factory and Registration Pattern

```text
NewDefaultFactory()
   ├─ Register("fast", → FastDoublingCalculator)
   ├─ Register("matrix", → MatrixExponentiationCalculator)
   ├─ Register("fft", → FFTBasedCalculator)
   └─ for each taggedRegistrations entry: register(f)

init() [in calculator_gmp.go, build tag: gmp]
   └─ taggedRegistrations += RegisterGMPCalculator → Register("gmp", → GMPCalculator)

Get(name) → lazy creation + double-check locking cache
GetAll() → lazily initializes all, returns copy
```

### Configuration Cascade

> **Figure — [`flows/config-flow.md`](architecture/flows/config-flow.md).**

Two different cascades, applied in this order.

**Everything except the three thresholds** — resolved entirely inside `ParseConfig`:

```text
CLI flags (highest priority)
   ↓ applyEnvOverrides(config, flagSet)  — skips any flag the user set explicitly
FIBCALC_* environment variables
   ↓
Static flag defaults (registerFlags)
```

**The three thresholds** (`Threshold`, `FFTThreshold`, `StrassenThreshold`):

```text
CLI flag / FIBCALC_* value                               ← HIGHEST
   │  ParseConfig sets ThresholdExplicit / FFTThresholdExplicit /
   │  StrassenThresholdExplicit (markExplicitThresholds)
   ↓ marker false
Valid v5 cached calibration profile (~/.fibcalc_calibration.json, CurrentProfileVersion = 5)
   │  applyProfileThresholds fills ONLY the non-explicit fields.
   ↓ no valid profile → config.ApplyAdaptiveThresholds()
Calibrated heuristics (Parallel 0/16384/32768, FFT 220000/110000, Strassen 1024/2048)
   ↓
Static defaults (in constants.go: 16384 / 220000 / 1024)
```

A fresh `--calibrate` / `--auto-calibrate` pass stays outside this rule: the user asked for a
measurement, so it is the measurement that is displayed, stored and applied.

### Presentation Layer Integration

*Figure — [`patterns/interface-hierarchy.md`](architecture/patterns/interface-hierarchy.md),
group "Observation Interfaces": it adds `ErrorHandler`, the third collaboration interface
of `internal/orchestration`, which both presenters also satisfy.*

```text
internal/orchestration (defines interfaces + relays FormatScientific / AppendScientificWords)
   ├─ ProgressReporter interface
   │    ├─ internal/cli/display.go → ProgressReporterFunc(DisplayProgress)
   │    ├─ internal/tui/bridge.go → TUIProgressReporter
   │    └─ NullProgressReporter (quiet mode, calibration timed passes, testing)
   └─ ResultPresenter interface
        ├─ internal/cli/presenter.go → CLIResultPresenter (O(1) --details, -o dedup)
        └─ internal/tui/bridge.go → TUIResultPresenter
```

### Calibration System Integration

```text
Three-tier calibration approach:

1. CACHED PROFILE (one file read, no benchmark)
   LoadOrCreateProfile(path) → check IsValid() (ProfileVersion == 5, ADR-0015 D6) → apply thresholds

2. QUICK MICRO-BENCHMARKS (MicroBenchTimeout = 400 ms)
   NewMicroBenchmark().RunQuick(ctx) → escalates to tier 3 when confidence < 0.5

3. FULL CALIBRATION (RunCalibration, PERF-14)
   ├─ registry["fast"] sweeps GenerateParallelThresholds() (widened through 65,536 bits)
   ├─ Untimed warm-up pass + 3 interleaved forward/reverse trials collapsed via medianDuration
   ├─ Progress channel nil (no concurrent terminal UI redraw inside timed window)
   ├─ FFT / Strassen filled from calibrated heuristics (220K / 1024-2048); Confidence = 0.33
   └─ SaveProfile(path) → persists v5 profile
```

`CompleteStrategy.Calibrate` (`--auto-calibrate` escalation) sweeps `GenerateQuickParallelThresholds()`, `GenerateFFTThresholds()` (12 candidates bracketing `220,000` bits), and `GenerateQuickStrassenThresholds()` (`768..4096`).

---

## 9) Configuration and Environment

> **Figure — [`flows/config-flow.md`](architecture/flows/config-flow.md).**

### Core CLI flags (selected)

| Flag | Meaning |
|---|---|
| `-n` | Fibonacci index (default: 100,000,000) |
| `-algo` | `all`, `fast`, `matrix`, `fft`, and `gmp` in a `-tags gmp` build |
| `-sequence` | Target sequence: `fib` ($F(N)$, default), `lucas` ($L(N)$, `"LUCC"` v1), or `pair` ($F(N)+L(N)$) |
| `-timeout` | Global execution timeout (default: 5m) |
| `-threshold` | Parallelism threshold (bits), `0` = auto (`16384`/`32768`), `-1` = disabled |
| `-fft-threshold` | FFT threshold (bits), `0` = auto (`220000` 64b / `110000` 32b), `-1` = disabled |
| `-strassen-threshold` | Strassen threshold (bits), `0` = auto (`1024`/`2048`). **No `-1`** |
| `-calibrate` / `-auto-calibrate` | Full calibration / startup calibration (v5 profile) |
| `-calibration-profile` | Profile path override |
| `-tui` | Launch TUI mode (non-STW `runtime/metrics` telemetry) |
| `-format` | Output format: `none`, `bin` (`"FIBC"` v1 / `"LUCC"` v1 binary), or `sci` ($O(1)$ scientific) |
| `-precision` | Significant digits for `sci` notation (`1..34`, default `7`, half-to-even) |
| `-list` / `-range` | Streaming list (`N`, `A..B`, `n1,n2,...`) or contiguous inclusive range `A..B` |
| `-calculate` (`-c`) | Print value in $O(1)$ scientific notation (`FormatScientific`, no base-10 conversion) |
| `-details` (`-d`) | Show metadata/perf details ($O(1)$ through `10B+`) |
| `-verbose` (`-v`) | Detailed value output in $O(1)$ scientific notation |
| `-quiet` (`-q`) | Minimal output (raw `"FIBC"` v1 or `sci` stream with `-format bin`/`sci`) |
| `-output` (`-o`) | Atomic write to file (`"FIBC"` v1 under `-format bin`, scientific otherwise) |
| `-completion` | Shell completion script (bash, zsh, fish, powershell) |
| `-progress-stderr` | Emit machine-parseable `[worker]` progress lines on stderr (`N >= 1M`) |
| `-cert-out` / `-verify` / `-compare-cert` / `-sign-key` | Cryptographic attestation (`TitanCert v1.1/v1.2`), RFC 6962 Merkle (`-merkle-chunk`/`-merkle-root`), and Ed25519 signing/verification (`-verify-pubkey`/`-require-ed25519`) |
| `--memory-limit` | Memory budget guard (`K`/`M`/`G`/`T`, e.g., `"8G"`, `"512M"`, `"1T"`) |
| `--gc-control` | `auto` (no final `runtime.GC()`) / `aggressive` (final purge) / `disabled` |

### Environment variable overrides (`FIBCALC_` prefix)

A `FIBCALC_*` variable is read only when the matching flag is absent from the command line, so the order is **CLI flags > env vars > static defaults** (`internal/config/env.go:applyEnvOverrides`).

Supported keys include:

- `FIBCALC_N`, `FIBCALC_ALGO`, `FIBCALC_SEQUENCE`, `FIBCALC_TIMEOUT`
- `FIBCALC_THRESHOLD`, `FIBCALC_FFT_THRESHOLD`, `FIBCALC_STRASSEN_THRESHOLD`
- `FIBCALC_VERBOSE`, `FIBCALC_DETAILS`, `FIBCALC_QUIET`, `FIBCALC_CALCULATE`
- `FIBCALC_CALIBRATE`, `FIBCALC_AUTO_CALIBRATE`, `FIBCALC_CALIBRATION_PROFILE`
- `FIBCALC_OUTPUT`, `FIBCALC_MEMORY_LIMIT`, `FIBCALC_GC_CONTROL`
- `FIBCALC_FORMAT`, `FIBCALC_PRECISION`, `FIBCALC_LIST`, `FIBCALC_RANGE`
- `FIBCALC_MACHINE_OUTPUT`, `FIBCALC_PROGRESS_STDERR`, `FIBCALC_TUI`, `FIBCALC_TUI_THEME`
- `FIBCALC_LOG_LEVEL`, `FIBCALC_PROFILE_MAX_AGE`

Also honors standard `NO_COLOR` behavior.

### Calibration profiles
- File-backed JSON profile (`~/.fibcalc_calibration.json` by default), **format v5** (`CurrentProfileVersion = 5`, `ADR-0015 D6`).
- Validity checks: `ProfileVersion == 5`, `NumCPU`, `GOARCH`, `WordSize`, and `CPUHeuristicKey`.

### Performance-Tuning Constants

| Constant | Value | Purpose |
|---|---|---|
| `DefaultParallelThreshold` | **16,384 bits** *(CLI heuristic: 16,384 / 32,768)* | Minimum operand size for parallel multiplication |
| `DefaultFFTThreshold` | **220,000 bits** *(calibrated `PERF-14`, 110,000 32-bit)* | Crossover point: math/big → FFT multiplication |
| `DefaultStrassenThreshold` | **1,024 bits** *(CLI heuristic: 1,024 / 2,048)* | Crossover: naive matrix → Strassen multiplication |
| `ParallelFFTThreshold` | **1,000,000 bits** (`ADR-0016 D3`) | Lower bound of the outer FFT parallelism window |
| `ParallelFFTMaxBits` | **4,000,000 bits** (`ADR-0016 D3`) | Upper bound of the outer FFT parallelism window `(1M, 4M]` |
| `defaultFermatRecursiveFFTThreshold` / `defaultFermatRecursiveFFTSqrThreshold` | **704 words** (`fermat.go`, recalibrated post-`ADR-0016 D3`) | Fermat residue size activating recursive negacyclic FFT multiply and square |
| `defaultNTTThresholdWords` | **192M words** (`192 << 20`, `ADR-0017`) | Product length activating 3-prime 64-bit 5-smooth 4-step NTT (`~F(18.56B)`) |
| `compactNTTMemoryThreshold` | **48 GiB** (`48 << 30`, `ADR-0017`) | Upper `--memory-limit` bound selecting Compact Karatsuba `N/2` NTT mode |
| `CalibrationN` | 10,000,000 | Default N for calibration benchmarks |
| `MaxPooledBitLen` | 50,000,000 bits | Maximum big.Int size kept in pool (~6.25 MB) |
| `ProgressReportThreshold` | 0.01 (1%) | Minimum progress delta before UI update |
| `ProgressBufferMultiplier` | 5 | Progress channel buffer = numCalcs × 5 |
| `MaxFibUint64` | 93 | F(93) is the largest Fibonacci fitting in uint64 |

---

## 10) Error Handling

### Typed errors

| Type | Purpose |
|---|---|
| `ConfigError` | Invalid configuration/flags/parameters |
| `MemoryError` | Requested memory exceeds available/configured constraints |
| `CalculationError` | Wraps underlying computation failure cause (with `Unwrap()`) |

Timeouts and cancellations carry no dedicated type: they are classified with
`errors.Is` against `context.DeadlineExceeded`/`context.Canceled` (OVR-07).

Additional helpers: `WrapCalculationError` (contextual wrapping with `%w` around a `CalculationContext`). Context classification is done inline in `ExitCodeFor` via `errors.Is`.

### Exit codes

| Code | Constant | Meaning |
|---:|---|---|
| `0` | `ExitSuccess` | Success |
| `1` | `ExitErrorGeneric` | Generic/unexpected error |
| `2` | `ExitErrorTimeout` | Timeout |
| `3` | `ExitErrorMismatch` | Cross-algorithm result mismatch |
| `4` | `ExitErrorConfig` | Configuration error |
| `130` | `ExitErrorCanceled` | Canceled (signal/context) |

`apperrors.ExitCodeFor` maps failures to an exit status; `cli.WriteCalculationStatus` writes the matching user-facing line.

---

## 11) Testing Strategy

> **What the documentation itself guarantees —
> [`architecture/validation/validation-report.md`](architecture/validation/validation-report.md).**

FibCalc uses a layered testing approach with **165 `*_test.go` files** (`44,869` test LOC, `1,024` tests, `62` benchmarks; coverage **92.0 %** Windows / **92.0 %** WSL2 as of `2026-12-28`, 90 % floor):

- **Unit tests:** extensive table-driven tests across all 24 packages (including `ntt_primes_test.go`, `ntt_3p64_test.go`, `ntt_kernels_asm_test.go`, `ntt_integration_test.go`, `fibc_test.go`, `lucc_test.go`, `oracle_test.go`, `lucas_test.go`, `invariants_test.go`, plus `24/24` packages green under `GOARCH=386`).
- **Golden file tests:** 26 canonical expected Fibonacci outputs (`N <= 200,000`, `internal/fibonacci/testdata/fibonacci_golden.json`), plus CLI output goldens.
- **Fuzz testing:** **7** Go fuzz targets (`FuzzFastDoublingConsistency`, `FuzzFFTBasedConsistency`, `FuzzFibonacciIdentities`, `FuzzProgressMonotonicity`, `FuzzMul`, `FuzzSqr`, `FuzzNTTMulSqr`).
- **Property-based tests:** `gopter` checks mathematical invariants (e.g., Cassini identity).
- **Benchmarks & Allocation Guards:** `testing.AllocsPerRun`, escape-analysis checks, cold-allocation subprocess tests (`TestColdAlloc_FastDoubling100K`, `TestColdAlloc_GMPCalculator1M`), and ABBA `benchstat` protocol (`ADR-0015 D7`).
- **Race detector & AST guards:** `go test -race -shuffle=on -count=1 ./...` + AST checks banning `runtime.ReadMemStats` in `memory/` and `tui/` (`PERF-01`, `PERF-06`).
- **E2E tests:** build and execute binary subprocesses in `test/e2e`.
- **Spy/mock patterns:** orchestration spy tests; implement `fibonacci.CoreCalculator` (`coreStub` in `internal/orchestration/contract_test.go`).

Typical commands:

```bash
go test -v -race -cover ./...
go test -bench=. -benchmem ./internal/fibonacci/
go test -fuzz=FuzzFastDoublingConsistency ./internal/fibonacci/
```

---

## 12) Build System

The project uses standard Go tooling + Makefile workflows.

### Key Make targets

- **Build:** `build`, `build-all`, `build-linux`, `build-linux-arm64`, `build-windows`, `build-windows-arm64`, `build-darwin`
- **Test/quality:** `test`, `test-short`, `coverage`, `benchmark`, `bench-baseline` (warm-up `1x` + `-count=8 -benchtime=3x`, `ADR-0015 D7`), `lint`, `security`, `vulncheck`, `check`
- **Dev hygiene:** `format`, `tidy`, `deps`, `upgrade`
- **PGO:** `pgo-profile`, `pgo-check`, `build-pgo`, `build-pgo-all`, `pgo-rebuild`, `pgo-clean`
- **Tools:** pinned in `scripts/tools.env` and run via `go run <pkg>@<version>`

### Version injection

Build-time version injection via linker flags:
```bash
-X github.com/agbruneau/Fib/CPU/internal/app.Version=$(VERSION)
-X github.com/agbruneau/Fib/CPU/internal/app.Commit=$(COMMIT)
-X github.com/agbruneau/Fib/CPU/internal/app.BuildDate=$(BUILD_DATE)
```

### PGO support
- Profile path: `cmd/fibcalc/default.pgo` (regenerated `2026-12-23` for `github.com/agbruneau/Fib/CPU`, `72,226` bytes; prior `2026-12-08` `ADR-0016` profile was `402,411` bytes)
- `make pgo-profile` generates profile from benchmark workload (`BenchmarkFibonacci/(FastDoubling|MatrixExp|FFTBased)` with `-benchtime=5s -count=3`).
- `make build-pgo` compiles with `-pgo=...`.
- Build target auto-detects PGO profile and uses it if present.

### Cross-compilation
- Both `make build-all` and `make build-pgo-all` cover Linux, Windows and macOS in `amd64` and `arm64`.

### GMP build tag
- Optional calculator in `internal/fibonacci/calculator_gmp.go` (Takahashi 2-squaring over `ncw/gmp`, `PERF-11`).
- Build with:

```bash
go build -tags=gmp -o fibcalc ./cmd/fibcalc
```

### Linting and security
- `.golangci.yml` configures comprehensive linting rules — **schema v2** (`golangci-lint@v2.15.0`, `0 issues.`).
- `gosec` enabled as a linter, plus standalone `make security`.
- Lint is a **hard** step of `scripts/check.sh` and `scripts/check.ps1`.

---

## 13) External Dependencies (direct)

From `go.mod`, direct dependencies are:

| Module | Purpose in FibCalc |
|---|---|
| `golang.org/x/sync` | `errgroup` for structured concurrent execution |
| `github.com/charmbracelet/bubbles` | Bubble Tea UI components (TUI) |
| `github.com/charmbracelet/bubbletea` | TUI framework (Elm architecture runtime) |
| `github.com/charmbracelet/lipgloss` | Terminal styling/theme for TUI |
| `github.com/leanovate/gopter` | Property-based testing |
| `github.com/ncw/gmp` | Optional GMP big integer backend (`gmp` build tag) |
| `github.com/shirou/gopsutil/v4` | Host CPU/memory sampling, called directly from `internal/tui` |
| `golang.org/x/sys` | Low-level OS/CPU support (including CPU feature usage) |

**Notable indirect dependencies:** Charmbracelet ecosystem (`x/ansi`, `x/cellbuf`, `x/term`, `colorprofile`), `go-ole` (Windows COM), `ebitengine/purego`, `tklauser/numcpus`, `golang.org/x/text`.

---

## 14) Architectural Decision Records (ADR)

> The entries below (ADR-001..ADR-010) form a **narrative log internal to this document**, with its own three-digit numbering. They do not map one to one onto the files of [`docs/adr/`](adr/) (the formal register `0001`..`0018`, four-digit numbering and different subjects); read that directory for the canonical ADRs, especially [ADR-0015](adr/0015-perf-audit-2026-12-decisions.md) (`v5.1.0`), [ADR-0016](adr/0016-audit-2026-12-08-scale-10b-decisions.md) (`F(10B)` scaling), [ADR-0017](adr/0017-hybrid-fermat-ntt-scale-100b.md) (`F(50B)`/`F(100B)` hybrid Fermat + 3-prime 64-bit `5-smooth` NTT), and [ADR-0018](adr/0018-ntt-asm-amd64-arm64.md) (`amd64` BMI2/ADX & `arm64` ASM NTT/Garner kernels).

### ADR-001: Using `sync.Pool` for Calculation States
- **Context:** Fibonacci calculations for large N require numerous temporary `big.Int` objects.
- **Decision:** Use `sync.Pool` + per-calculator GC-immune `stateCache` (shared by `FastDoubling` and `FFTBased` since `PERF-07`) to recycle `CalculationState` and `matrixState` objects.
- **Guard:** Objects exceeding `MaxPooledBitLen` (50M bits / ~6.25 MB) are discarded to prevent memory bloat.

### ADR-002: Dynamic Multiplication Algorithm Selection
- **Context:** Recursive Schönhage–Strassen FFT (`PERF-13`, $O(n \log n \log \log n)$) outperforms Karatsuba above ~220,000 bits.
- **Decision:** `DefaultFFTThreshold = 220,000` bits (`PERF-14`, `docs/audits/bench-fft-threshold-2026-12.txt` in Git history — see [`docs/audits/INDEX.md`](audits/INDEX.md)). On `"fast"`, `AdaptiveStrategy.executeTakahashiStep` switches at `FK.BitLen() > FFTThreshold`; on `"matrix"`, `matrix_ops.go` and `smartMultiply` switch per operand pair; on `"fft"`, FFT runs unconditionally. Canonical routing: [`docs/algorithms/FFT.md` § FFT Routing](algorithms/FFT.md#fft-routing).

### ADR-003: Adaptive Parallelism
- **Context:** Parallelism has synchronization cost exceeding gains for small operands.
- **Decision:** Enable parallelism above `ParallelThreshold` (default `16,384` bits; CLI heuristic `16,384`/`32,768` bits, `ADR-0016 D3`). Suppress during FFT on both Fast Doubling and Matrix outside the empirically calibrated L3 window **`(ParallelFFTThreshold = 1M, ParallelFFTMaxBits = 4M]` bits** (`ADR-0016 D3`).

### ADR-004: Interface-Based Decoupling (Orchestration → Presentation)
- **Context:** Orchestration was importing CLI packages, violating Clean Architecture.
- **Decision:** Define `ProgressReporter` and `ResultPresenter` interfaces in orchestration (and relay `FormatScientific`/`AppendScientificWords` via `fibonacci` → `orchestration` → `cli`, with leaves `internal/fibc` and `internal/oracle` imported only by `internal/cli`, keeping **49 exact edges** across **24 packages** in `internal/arch_test.go`).

### ADR-005: Calculation Arena for Contiguous Allocation
- **Context:** Per-buffer GC tracking adds significant overhead for very large N, while a `10×` arena wasted ~6 GiB at `F(10B)`.
- **Decision:** Pre-allocate contiguous **`~2.66 × wordsNeeded`** interior arena (`w/2 + w/32 + 512` words × 5 slots, `ADR-0016 D2`) and write the final `i == 0` step directly to a heap-allocated `detachedResult` for zero-copy handoff (dropped cleanly by `releaseArenaBeforeGiantFinal` before giant NTT products, `ADR-0017 D3`).

### ADR-006: GC Control During Large Calculations
- **Context:** Go's default `GOGC=100` lets the live heap double before a cycle runs, while `runtime.ReadMemStats` triggers STW pauses and `3 × Sys` undershot `--algo all` working sets.
- **Decision:** Disable GOGC for `N >= 1M` (`auto` mode), read non-STW `runtime/metrics`, set overflow-safe `GOMEMLIMIT` floor `max(3*sysBytes, 2*EstimateMemoryUsage(n))` without overriding explicit user limits, and restrict synchronous `runtime.GC()` on exit to `GCModeAggressive` (`PERF-01`, `ADR-0015 D5`).
- **Results:** Verified `gc_cycles=0` across all three calculators under `--algo all` at `N = 10M` and `N = 100M` (`docs/audits/mem-baseline-2026-12.txt` in Git history — see [`docs/audits/INDEX.md`](audits/INDEX.md)).

### ADR-007: Observer Pattern for Progress Reporting
- **Context:** Progress reporting was tightly coupled to channel-based communication.
- **Decision:** `ProgressObserver` + `ProgressSubject.Freeze()` lock-free snapshot (skipped altogether when `progressChan == nil`, `PERF-07`).

### ADR-008: Framework Pattern for Algorithm Loops
- **Context:** Fast Doubling and FFT-Based algorithms shared identical loop structures with different multiplication strategies.
- **Decision:** `DoublingFramework` (Takahashi 2-squaring via `takahashiStepExecutor`, `PERF-09`, with 3-product `DoublingStepExecutor` fallback) and `MatrixFramework` (`PERF-08` endpoints) own bit-iteration, progress reporting, and context checks.

### ADR-009: Hardware heuristic for the default thresholds
- **Context:** Thresholds left at 0 (auto) should reflect empirical crossover behavior without needing a benchmark on every run.
- **Decision:** `internal/config/thresholds.go` sets calibrated heuristics (`Parallel`: `0`/`16384`/`32768`; `FFT`: `220,000` 64-bit / `110,000` 32-bit; `Strassen`: `1,024`/`2,048`, `PERF-05` & `PERF-14`). Calibration profiles use `CurrentProfileVersion = 5` (`ADR-0015 D6`) and carry `cpu_heuristic_key` to invalidate stale caches.

### ADR-010: Arithmetic backends other than GMP (research decision)
- **Context:** external libraries (FLINT and others) could be evaluated for research comparison; build load, licences and heterogeneous CI.
- **Decision:** No further C/C++ integration on `main` until a reproducible build matrix, a licence review and equivalence tests on a subset of `N` are in place. Supported extension point: `Register` on a factory built with `fibonacci.NewDefaultFactory()`, or `taggedRegistrations` from `init()` (the `gmp` model).
- **Results:** **No-go** for a second mandatory backend; see [docs/algorithms/GMP.md](algorithms/GMP.md) (including the `PERF-11` `C.mpz_fib_ui` vs `ncw/gmp` evaluation).

---

## Appendix: Architectural Notes for New Engineers

Suggested entry order, figure first and section as legend:
[§6](#6-data-flow-cli-input-to-final-result) — its figure is at its head —, then
[`dependency-graph.md`](architecture/dependency-graph.md) with
[§2](#2-high-level-architecture-clean-architecture), then the figure of the pipeline you
care about ([§7](#7-algorithm-layer)). The [figure map](#0-figure-map) gives the eleven
correspondences.

- Start from `cmd/fibcalc/main.go` and trace into `internal/app`.
- For execution semantics, read `internal/orchestration` first.
- For algorithm internals, focus on:
  1. `internal/fibonacci/fastdoubling.go` + `doubling_framework.go`
  2. `internal/fibonacci/matrix.go` + `matrix_framework.go` + `matrix_ops.go`
  3. `internal/fibonacci/strategy.go` (understand the 2 strategies)
  4. `internal/fibonacci/fft.go` + `internal/bigfft`
- For user interaction, study `internal/cli` and `internal/tui` presenters.
- For operational tuning, use `docs/CALIBRATION.md`, `docs/PERFORMANCE.md`, and Makefile PGO targets.
- Ten of the eleven figures and their validation report live in
  [`docs/architecture/`](architecture/README.md); the eleventh heads
  [§6](#6-data-flow-cli-input-to-final-result). Maintenance rule: **if a figure already
  covers the question, ARCH.md cites it; it does not draw a second one.** A change of
  shape is fixed in the figure, then in the legend that explains it.

This architecture intentionally emphasizes separation of concerns, algorithmic interchangeability, and performance-tuning hooks while keeping orchestration and presentation decoupled.

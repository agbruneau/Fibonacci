# Design Patterns — FibCalc (`CPU/`)

**Authoritative inventory.** It is here — and nowhere else — that the list
of patterns in use in FibCalc (`CPU/`) is kept, each with its rationale and its implementation
site. [`docs/ARCH.md` §5](../../ARCH.md#5-design-patterns) points to it and keeps
no copy: until 2026-09-04 the two files each kept their own table
(14 entries on one side, 11 on the other, different sets, no mutual reference);
the table below is their union, reconciled against the source.

Companion: the [`interface-hierarchy.md`](./interface-hierarchy.md) figure for the
interfaces involved. Canonical decision register: [`docs/adr/`](../../adr/)
(`docs/ARCH.md` §14 is a separate narrative log, with its own three-digit
numbering — it does not index the register, it points to it).

Sites are given by file and by symbol, without line numbers: those drift
with every edit, whereas a `grep` for the symbol stays true.

## Inventory — 16 patterns

| Pattern | Why it exists | Implementation site |
|---|---|---|
| **Decorator** | Adds the cross-cutting concerns — fast path N ≤ 93, observer adaptation, monotone GC control, FFT cache configuration (skipped for `gmp`), memory budget guard — without touching the algorithm cores (FFT pool warm-up is lazy at `bigfft` entry points) | `FibCalculator` wrapping `CoreCalculator`, `internal/fibonacci/calculator.go` |
| **Strategy** | Lets the multiplication policy be swapped according to the workload or the measurement intent | `Multiplier` / `DoublingStepExecutor` (plus internal `takahashiStepExecutor`) with `AdaptiveStrategy` and `FFTOnlyStrategy`, `internal/fibonacci/strategy.go`; calculators in `fastdoubling.go`, `matrix.go`, `fft_based.go` |
| **Interface Segregation (ISP)** | A consumer that only needs to multiply/square depends on the narrow interface; only the loop frameworks take the wide one | `Multiplier` (narrow: `Multiply`/`Square`) vs `DoublingStepExecutor` (wide: `+ExecuteStep`/`+ExecuteFinalStep`), `internal/fibonacci/strategy.go` |
| **Factory + Registry** | Centralized registration, lookup and caching of calculators, with lazy creation and double-checking under lock | `DefaultFactory` (`internal/fibonacci/registry.go`), consumed via `orchestration.CalculatorSource` and `app.CalculatorRegistry` — interfaces defined on the consumer side since 2026-09-07 |
| **Observer** | Decouples progress production from its consumers (UI, log) and admits several at once | `progress.ProgressSubject` + `ProgressObserver` implementations, `internal/progress/observer.go`, `observers.go` |
| **Framework (Template Method)** | The framework owns the loop (bit iteration, `advanceUint64Prefix`, Takahashi 2-squaring, `takahashiCombine`, progress reporting, context checks) and delegates step arithmetic to a pluggable strategy | `DoublingFramework` (`internal/fibonacci/doubling_framework.go`), `MatrixFramework` (`matrix_framework.go`) |
| **Facade** | `app.Application` hides flag parsing, mode dispatch (`-list`/`-range`/`-format none|bin|sci`/`-tui`/`-calibrate`) and the error → exit code translation | `internal/app/app.go`, type `Application` and method `Run` |
| **Adapter** | Two uses: a function promoted to `ProgressReporter` without a dedicated type; the `gopsutil`/`runtime/metrics` host probes converted into Bubble Tea messages | `orchestration.ProgressReporterFunc` (`internal/orchestration/interfaces.go`) wrapping `cli.DisplayProgress`; `sampleSysStatsCmd` / `sampleMemStatsCmd` (`internal/tui/commands.go`) |
| **Object Pool** | Reduces allocations and GC pressure on hot paths | `sync.Pool` of Fibonacci state (`internal/fibonacci/fastdoubling.go`, `AcquireStateForN`/`ReleaseStateWithResult`) and the 5 pointer-boxed pool hierarchies of `internal/bigfft/pool.go` (51 standard classes up to `k=18` + 20 lazy 64-bit `largeWordPools` classes `20M..512M` words with `ReserveLargeWordCap` / `PurgeLargeWordPools`). Capped by `MaxPooledBitLen` = 50,000,000 bits (`internal/fibonacci/common.go`) |
| **Arena Allocator** | Pre-sizes a contiguous interior block (`~2.66 × wordsNeeded` across 5 slots, `ADR-0016 D2`) for the backing arrays of the state `big.Int`s, dropped cleanly before giant NTT final products (`releaseArenaBeforeGiantFinal`, `ADR-0017`) | `memory.CalculationArena`, `internal/fibonacci/memory/arena.go` (`ArenaSizingForN`, `PreSizeFromArena`) |
| **Bump Allocator** | 4-tier pooled (`4K/64K/1M/16M`) batched temporary allocations with O(1) `Reset`, `save`/`restore`, `Cap()`, and `DiscardBumpAllocator` for Fermat → NTT handoff | `bigfft.BumpAllocator`, `internal/bigfft/bump.go` |
| **Cache (LRU) — FFT transforms** | Reuses forward transforms (`PolValues`) bounded in entries **and** bytes (`min(48×F(n), 512 MiB)`), with domain-separated `hash/maphash` (`REV-14`, copy outside `RLock`) plus intra-op `localFFTCache` on matrix multiplies | `internal/bigfft/fft_cache.go` (`TransformCache`) and `internal/fibonacci/matrix_ops.go` (`localFFTCache`). Consulted only by `"matrix"`, `FFTOnlyStrategy.Multiply`/`Square`, and `calibration/microbench.go` — **no doubling loop reads it** |
| **Circuit Breaker (lightweight)** | Exits before OOM using piecewise `EstimateMemoryUsage` (`15.81 GiB` @ 10B, `26.10 GiB` @ 50B, `38.22 GiB` @ 100B, `ADR-0017 D4`) and automatically switches giant NTT final multiplies to Compact Karatsuba `N/2` mode when `0 < --memory-limit < 48 GiB` | `memory.EstimateMemoryUsage` (`internal/fibonacci/memory/budget.go`); enforced by `Application.validateMemoryBudget` (`internal/app/calculate.go`, returning `ExitErrorConfig`) and `fibonacci.CanCalculate` |
| **Zero-Copy Result Return** | Avoids an O(n) copy of the final `F(n)` on both calculators: `MatrixFramework` steals `res.a` (no arena), while `DoublingFramework` allocates the final `i == 0` result into heap-detached `s.detachedResult` handed off zero-copy by `extractDetachedOrCopy` (`ADR-0016 D2`; arena-aliased slots still deep-copy) | `MatrixFramework.ExecuteMatrixLoop` (`internal/fibonacci/matrix_framework.go`) and `extractDetachedOrCopy` / `releaseStateWithResult` (`internal/fibonacci/fastdoubling.go`) |
| **Generics with Pointer Constraints** | A single task execution for multiplications and squarings, without duplication | `executeTasks[T any, PT interface{*T; task}]`, `internal/fibonacci/common.go` |
| **GC Controller** | Monotone, idempotent (`gcAppliedLimit`, `begun atomic.Bool`, `runtime/metrics`) GC suspension during large computations (`gc = 0` on `1M..10B` without manual `GOMEMLIMIT`) with `debug.SetMemoryLimit` safety net | `memory.GCController`, `internal/fibonacci/memory/gc_control.go` (`WithGC`, `Begin`, `End`) |

## Engineering mechanisms — 5

Not design patterns in the catalog sense, but recurring choices a reader
meets throughout the code.

| Mechanism | Detail | Site |
|---|---|---|
| **Run-time configurable threshold heuristics** | Adaptive estimate derived from CPU core count and machine word size (`16384/32768`, `220000/110000`, `1024/2048`) | `internal/config/thresholds.go`, `hardware.go` |
| **Progress aggregation through a buffered channel** | Buffer = `numCalcs × ProgressBufferMultiplier`, with `ProgressBufferMultiplier = 5` | `internal/orchestration/orchestrator.go` |
| **Lock-free observer snapshot** | `Freeze()` copies the observer slice once and returns a `ProgressCallback` closure: no more lock acquisition in the hot loop | `ProgressSubject.Freeze`, `internal/progress/observer.go` |
| **Semaphore-based concurrency limiting & work-stealing** | **Two** distinct semaphores, both sized to `runtime.GOMAXPROCS(0)` (`ADR-0016 D6`): task semaphore in `fibonacci` and FFT/NTT semaphore in `bigfft` paired with atomic lock-free `parallelSteal` work-stealing | `getTaskSemaphore` (`internal/fibonacci/common.go`), `getSemaphore` & `parallelSteal` (`internal/bigfft/fft_recursion.go`) |
| **Functional options** | Construction of the `Application` through options, including the injection of a calculator factory for tests | `AppOption`, `WithFactory`, `internal/app/app.go` |

## Cross-cutting contracts

- **Concurrency**: goroutines always have a bounded lifecycle; error
  propagation goes through `errgroup`, through the 1-alloc `parallel2Result` (`executeParallel2`, used by Takahashi 2-squaring and `GMPCalculator`), or through `parallel3Result` (`executeParallel3`) on the fallback hot path (`internal/fibonacci/common.go`, `doubling_framework.go`).
- **Resource ownership**: every state acquisition is paired with a release
  in the same scope (`AcquireStateForN`/`ReleaseStateWithResult`, or the
  shared `stateCache` variants `acquireStateForN`/`releaseStateWithResult`). Both
  `FastDoublingCalculator` and `FFTBasedCalculator` embed `stateCache`, whose
  GC-immune slot (`cachedState`) retains states whose `arenaCapWords` and
  `bump.Cap()` both stay within `maxCachedArenaWords` (`4M` words ≈ `32 MiB`,
  covering `n` up to `~138M`). When a cached or pooled state owns an arena,
  every `*big.Int` slot must be detached (`s.FK = new(big.Int)` and so on) before
  the state reaches either sink — otherwise the arena would alias data that the
  next occupant overwrites (`clearStateAliases`, called unconditionally by
  `finalizeStateReleaseTo` in `internal/fibonacci/fastdoubling.go`). Before a
  giant NTT final multiply (`> 192M` words), `releaseArenaBeforeGiantFinal`
  drops the arena, `s.bump` (`DiscardBumpAllocator`), and `largeWordPools`
  (`PurgeLargeWordPools`) and returns spans to the OS.

## Maintenance notes

- This file documents the *current* code; it is not a catalog of intentions. An
  added pattern is declared here, with its site.
- A pattern removed from the code is removed from here. There is no second table to
  keep in sync: [`ARCH.md` §5](../../ARCH.md#5-design-patterns) cites only the five
  patterns its own narration depends on, and points to this file for the rest.
- For relations between packages, see [`dependency-graph.md`](../dependency-graph.md);
  for interfaces, [`interface-hierarchy.md`](./interface-hierarchy.md).

---
[← Back to the architecture hub](../README.md) · Narrative legend: [`ARCH.md` §5](../../ARCH.md#5-design-patterns)

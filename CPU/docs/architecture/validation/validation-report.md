# Architecture Validation

**Project**: FibCalc (github.com/agbruneau/Fib/CPU)

This document records the architectural invariants that the documentation
suite asserts and that have been checked against the source code. It is a
living reference, not a point-in-time process artifact: when the structure
changes, re-verify the items below and update them in place.

---

## Layer tightness & dependency direction

The project follows Clean Architecture with the dependency hierarchy:

```
cmd → app → orchestration → fibonacci → bigfft

config is a SIBLING of orchestration, not a layer below fibonacci: it is
imported by app, cli, tui and calibration, and by nothing inside
fibonacci or bigfft. internal/arch_test.go allows config exactly the two
documented lateral imports config → fibonacci/memory and config → ui, and
nothing else (its allowlist names every edge of the graph, since 2026-10-10).

leaves (zero internal imports): bigfft, apperrors, clock, fibc, format,
                                metrics, oracle, progress, ui, testutil,
                                fibonacci/fibmath, cli/completion
                                (fibonacci/threshold was one until its
                                removal on 2026-09-23; fibonacci/memory
                                stopped being one on 2026-09-07: it imports
                                fibonacci/fibmath)
```

The `internal_test` package doc comment in `internal/arch_test.go` states the same chain.

**How to re-verify the graph yourself.** The pipeline below (POSIX shell,
from the repository root) extracts the direct internal imports, renames them
with the diagram's node identifiers, and compares the resulting set with
the one `dependency-graph.md` draws. It must print nothing:

```sh
go list -deps=false -f '{{$p := .ImportPath}}{{range .Imports}}{{$p}} -> {{.}}
{{end}}' ./... \
 | grep -E '^github\.com/agbruneau/Fib/CPU/\S+ -> github\.com/agbruneau/Fib/CPU/internal/' \
 | sed 's|github.com/agbruneau/Fib/CPU/||g' \
 | sed -E 's|internal/fibonacci/memory|fibmem|g;
           s|internal/fibonacci/fibmath|fibmath|g;
           s|internal/cli/completion|completion|g; s|cmd/fibcalc|main|g;
           s|internal/fibonacci|fib|g; s|internal/orchestration|orch|g;
           s|internal/calibration|calib|g; s|internal/||g' \
 | sed 's/ \[main\]$//' | sort -u > /tmp/real.txt
grep -oE '^ +[a-z]+ --> [a-z]+$' docs/architecture/dependency-graph.md \
 | sed 's/^ *//; s/-->/->/' | sort -u > /tmp/drawn.txt
diff /tmp/real.txt /tmp/drawn.txt
```

Updated through **[ADR-0018](../../adr/0018-ntt-asm-amd64-arm64.md)**, `TitanCert v1/v1.1/v1.2` + Lucas `"LUCC"` v1 unification, and Phase 3b scientific notation consolidation in `internal/fibc/scientific_words.go` (18 ADRs `0001`–`0018`, 100% binary `"FIBC"` v1 / `"LUCC"` v1 convergence with zero base-10 / `--last-digits` residue, `-sequence fib|lucas|pair`, `-format none|bin|sci`, `-list`, `-range`, `--memory-limit`, `-verify`/`-compare-cert`, and the hybrid Fermat + 3-prime 64-bit 5-smooth 4-step NTT engine with `amd64` BMI2/ADX & `arm64` ASM kernels in `internal/bigfft`): **24 packages** (`22` production) and **50 direct internal imports**, enforced at every `go test` by `internal/arch_test.go` (`TestArchitectureLayering`). The `internal/fibc` leaf (imported by `internal/cli` and `internal/tui`) carries the 256 KiB 4×-unrolled `"FIBC"` v1 / `"LUCC"` v1 binary codec, RFC 6962 Merkle, `sci61` and $O(1)$ scientific formatting (`0 unsafe`), `internal/oracle` (imported solely by `internal/cli`) carries the `TitanCert v1/v1.1/v1.2` cryptographic oracle (`0 unsafe`), while `internal/bigfft` stays a zero-internal-import kernel leaf (`29` non-test files: `25 .go + 4 .s` covering Fermat/memory, NTT, and `amd64`/`arm64` ASM).

Earlier readings: re-run on **2026-10-10**, after the addition of `internal/clock` (imported by
`orchestration` and `calibration`): `47` lines on each side, empty `diff`.

Run on **2026-09-23**, after the removal of `fibonacci/threshold`
(EVAL-10): `45` lines on each side, empty `diff` — the diagram is
the exact set of direct internal imports, neither a superset nor a
subset (48 at the previous reading of 2026-09-07; the three edges into
`fibonacci/threshold`, from `app`, `fibonacci` and `orchestration`, went
away with the package). On this reading, `internal/fibonacci` imports
`apperrors`, `bigfft`, `fibonacci/fibmath`, `fibonacci/memory`, `progress` — not
`config`; and `internal/bigfft` imports no internal package.

Verified properties (against Go `import` declarations in source):

| Invariant | Status | Evidence |
|-----------|--------|----------|
| `orchestration` does not import `cli` | Holds | No `internal/cli` import in `internal/orchestration/*.go` |
| `orchestration` does not import `tui` | Holds | No `internal/tui` import in `internal/orchestration/*.go` |
| `cli` depends on `orchestration` (not the reverse) | Holds | `internal/cli` imports `internal/orchestration` |
| `tui` depends on `orchestration` (not the reverse) | Holds | `internal/tui` calls orchestration entry points |
| `app` is the composition root | Holds | `internal/app` imports `cli`, `tui`, `orchestration`, `fibonacci`, `config`, `apperrors` |
| `internal/**` does not leak into `cmd/**` | Holds | `cmd/fibcalc` imports `internal/app` and `internal/apperrors` (the `Exit*` codes it hands to `os.Exit`) and nothing else |

Only two of the diagrams carry package-import edges, and both were
re-verified arrow-by-arrow against the `go list` command above:

- `dependency-graph.md` — exact and complete. Its **50 arrows** match, one for
  one, the **50 direct internal imports** `go list` reports across the **24 packages**
  (`cmd/fibcalc` 2, `app` 10, `calibration` 6, `cli` 10 [including `cli → fibc` and `cli → oracle`], `config` 3,
  `fibonacci` 5, `fibonacci/memory` 1, `orchestration` 5, `tui` 8 [including `tui → fibc`]; every
  other package is a leaf — verified mechanically by `internal/arch_test.go`). Previous counts: `49` before `tui → fibc` was added in Phase 3b, `48` before `internal/oracle` was added, `47` on 2026-10-10 before `internal/fibc` was added. **Re-verified 2026-09-07** after the "livre"
  audit: `calibration → format` and `calibration → ui` are gone (T16);
  `cli → calibration`, `orchestration → fibonacci/threshold` and the two arrows
  into the new `fibonacci/fibmath` leaf (from `fibonacci` and
  `fibonacci/memory`, T20) are new.
  **Corrected 2026-09-04.** The earlier reading claimed 45 edges and was wrong
  on three of them, all three around `cli/completion` and `cmd`:
  `cmd/fibcalc → errors` was missing; `cli → cli/completion` was drawn but
  does not exist (`internal/cli` never imports it — only `doc.go` mentions it
  in prose); and the real importer, `app → cli/completion`
  (`internal/app/app.go` import block, used by `runCompletion` →
  `completion.Generate`), was missing. The same three corrections were applied
  to `container-diagram.md`'s `Rel(entry, support, …)`,
  `Rel(app, support, …)` and `Rel(cli, support, …)` labels.
  (Previously re-verified 2026-09-03, 2026-08-07 and 2026-07-11 — audit
  Fable5 ARCH-01 — each time against the same command but with the miscount
  carried forward.)
- `container-diagram.md` — every `Rel` **between two `Container`s** is a
  real import. The one exception is `Rel(user, entry, "Invokes")`, a
  `Person` → `Container` relation that is not an import at all. The
  `orch → config` edge the diagram used to draw was **false**:
  `internal/orchestration` imports only `apperrors`, `clock`, `fibonacci`,
  `fibonacci/memory`, `progress`. The leaf container now groups the **twelve**
  support/leaf packages (`apperrors`, `clock`, `fibc`, `format`, `metrics`,
  `oracle`, `progress`, `ui`, `testutil`, `fibonacci/memory`, `fibonacci/fibmath`,
  `cli/completion` — all with zero internal imports except `fibonacci/memory` →
  `fibonacci/fibmath`), and the **eight** `Rel(*, support, …)` labels (`entry`,
  `app`, `config`, `orch`, `fib`, `cli` including `fibc` and `oracle`, `tui`, `calib`)
  enumerate every remaining direct internal import (including `tui` → `fibc`).

`system-context.md` has no package edges at all — its four `Rel`s are
to a Person and three external systems. `component-diagram.md` is a
`classDiagram`: its arrows are class relations, not imports, and they are
**not** covered by the import check above. Three of them were false and were
corrected on 2026-08-07:

- `CoreCalculator <|.. FibCalculator` was drawn as a realization.
  `*FibCalculator` has `Name`, `Calculate` and `CalculateWithObservers` and no
  `CalculateCore`, so it does not implement `CoreCalculator` — it composes one
  (`-core CoreCalculator`). Now an aggregation. Same fix applied in
  `patterns/interface-hierarchy.md`.
- `DoublingFramework --> ProgressSubject` — neither framework ever receives a
  `*ProgressSubject`; `ExecuteDoublingLoop` and `ExecuteMatrixLoop` both take a
  `progress.ProgressCallback`. Retargeted.
- `AdaptiveStrategy --> TransformCache` — cached *transforms* are read only
  through `TransformCachedWithBump` / `Mul` / `Sqr` / `MulTo` / `SqrTo`,
  which the *matrix* path enters via `localFFTCache` + `executeMatrixFFTProducts`
  / `square*MatrixElementsFFT` or `smartMultiply`/`smartSquare`.
  `executeTakahashi*StepFFT` calls `TransformWithBump` (or NTT `SqrNTTTo` /
  `MulNTTFinalTo` above `192M` words), never `TransformCachedWithBump`, and
  `AdaptiveStrategy.executeTakahashiStep` routes every operand with
  `state.FK.BitLen() > opts.FFTThreshold` there (`internal/fibonacci/strategy.go`),
  so the operands left below it never clear `smartMultiply`'s own FFT gate.
  Retargeted to `MatrixFramework`. `configureFFTCache` (`internal/fibonacci/options.go`)
  remains the single place that configures the global cache (`512 MiB` cap,
  skipped when `skipFFTCacheConfig()` returns true on `GMPCalculator`).

Class *members* (field/method listings in `component-diagram.md`) drift
independently from both checks; they were last corrected on 2026-08-07 —
`tempAllocator`/`BumpAllocator`/`poolAllocator` methods and the
`DynamicThresholdManager` threshold getters had been shown as exported when the
source has them unexported, `AdaptiveStrategy` carried a field the `struct{}`
does not have, and `MatrixFramework` was drawn holding a `Multiplier` instead of
its `SquareFunc`. Re-verify members separately from the edge check.

## Interface & pattern claims

The design-pattern catalogue lives in exactly **one** file since 2026-09-04:
[`../patterns/design-patterns.md`](../patterns/design-patterns.md). Before that date
[`docs/ARCH.md`](../../ARCH.md) §5 carried a second, independently maintained table
(14 entries against 11, overlapping but not equal, neither mentioning the other); the two
were merged into the file above and `ARCH.md` §5 now links to it instead. `../README.md`
§4 enumerates it but does not restate the sites. The interface signatures in
[`../component-diagram.md`](../component-diagram.md) and
[`../patterns/interface-hierarchy.md`](../patterns/interface-hierarchy.md) are maintained
to match source. Notable narrow/wide interface contracts:

- `Calculator` (decorated façade) / `CoreCalculator` (algorithm kernel wrapped by `FibCalculator`) — both exported, `internal/fibonacci/calculator.go`
- `Multiplier` (narrow) extended by `DoublingStepExecutor` (wide)
- `ProgressObserver` — `internal/progress/` / `ProgressReporter` — `internal/orchestration/`
- `CalculatorSource` — `internal/orchestration/interfaces.go`, consumer-defined; `app.CalculatorRegistry` (`internal/app/app.go`) embeds it and adds `GetAll`. `fibonacci.DefaultFactory` satisfies both; the producer-side `CalculatorFactory` was removed on 2026-09-07 (T17)

## Execution flows

The drawings live under [`../flows/`](../flows/) — except the CLI flow, whose `flowchart`
sits at the head of [`docs/ARCH.md` §6](../../ARCH.md#6-data-flow-cli-input-to-final-result),
above the ten numbered steps that are its legend. The other legends live in
[`docs/ARCH.md`](../../ARCH.md) §§6-8, which cite each subgraph by name rather than
re-drawing it. When a path changes, correct the figure first, then its legend:

- CLI path: `main()` → `app.New()` → `app.Run()` → orchestration → output
- TUI path: dispatch → `tui.Run()` → Bubble Tea model lifecycle
- Configuration resolution: CLI flags → env vars → defaults, **uniformly**, the
  three thresholds included since audit M-03 (2026-09). `ParseConfig` marks
  `Threshold`/`FFTThreshold`/`StrassenThreshold` explicit when the user supplied
  them by flag or by `FIBCALC_*` (`internal/config/env.go:markExplicitThresholds`);
  a valid cached calibration profile then fills only the ones left unmarked
  (`internal/app/app.go:New`,
  `internal/calibration/calibration.go:LoadCachedCalibration` → `applyProfileThresholds`),
  and adaptive estimation fills those still at 0 when no valid profile loads.
  Before M-03 the profile overwrote all three unconditionally
- Per-algorithm: `FibCalculator` decorator → `DoublingFramework` /
  `MatrixFramework` → strategy dispatch

## Maintenance

When refactoring package boundaries, re-check the dependency-direction
table above and the Mermaid diagrams. A future tooling step (Makefile or
pre-commit) that parses documented interface signatures and compares
them against source (via reflection or AST) would let this drift be
detected automatically.

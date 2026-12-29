# Testing Strategy

## Overview

The Fibonacci Calculator project uses a layered testing strategy that
combines unit tests, golden file validation, fuzz targets replayed as seed
regression tests on every gate plus scheduled/manual mutation fuzzing (see
[Fuzz Testing](#fuzz-testing)), property-based
testing, panic-contract testing, an architecture-layering gate, benchmark
testing, and end-to-end testing. The test suite spans **165 test files** across the
**24 packages** (`22` production; `44,869` test LOC, **`1,024` tests**, **`62` benchmarks**, **`7` fuzz targets** including `FuzzNTTMulSqr`, `4` `gopter` properties, `26` goldens `N <= 200,000` — recount with `git ls-files '*_test.go' | wc -l` rather
than trusting a dated figure) and covered **92.0 % (Windows) / 92.0 % (WSL2) of statements**
on `2026-12-28` (`go1.27.5`, post-[ADR-0018](adr/0018-ntt-asm-amd64-arm64.md) and `LUCC` v1 / `TitanCert v1.2`; prior readings: 93.9 % Win / 93.8 % WSL2 on `2026-12-23`, 93.4 % Win / 93.3 % WSL2 post-[ADR-0017](adr/0017-hybrid-fermat-ntt-scale-100b.md), 93.1 % WSL2 / 93.3 % Win at `5b93e9a`, 94.3 % on 2026-11-07, 96.0 % on 2026-10-11). Only the **90 %**
floor is enforced — by `make coverage-check`, `scripts/check.ps1`, `scripts/check.sh`, and the CI
`cpu-gate` job; `make coverage` renders `coverage.html` and asserts nothing. The
margin between the reading and the floor is unenforced slack, not a
guarantee; see [Coverage](#coverage) for the command that re-dates the figure.

All tests follow standard Go conventions: table-driven subtests, `t.Parallel()` for independent cases, and the `-race` flag run locally (requires CGO).

## Quick Reference Commands

```bash
go test -v -race -cover ./...                          # All tests with race detector
go test -v -short ./...                                # Skip slow tests
go test -v -run TestFastDoubling ./internal/fibonacci/  # Single test
go test -bench=. -benchmem ./internal/fibonacci/        # Benchmarks
go test -fuzz=FuzzFastDoublingConsistency ./internal/fibonacci/  # Fuzz tests (one target per -fuzz run)
```

Makefile targets (require `make`):

```bash
make test              # go test -v -race -cover ./...
make coverage          # Generate coverage.html
make check             # delegates to scripts/check.sh: build + vet + test -race -coverprofile + `-tags gmp` step (3b) + lint (HARD since GATE-01) + coverage floor
```

> `make test` and `make check` (via `check.sh`) use `-race` unconditionally,
> which requires CGO and a C compiler. The PowerShell gate `scripts/check.ps1`
> also **requires `-race` by default** (audit D4 2026-09-03, hardened by `PRE-13`):
> it probes `go env CGO_ENABLED` and `gcc`/`clang` on `PATH`, enables `-race`
> when both are present, and **fails hard** when unavailable unless the caller
> explicitly passes `-AllowNoRace`. `make test-win` is the explicit no-race
> Makefile fallback.

## Table-Driven Unit Tests

The standard test pattern uses table-driven subtests with `t.Parallel()`. Every algorithm is validated against a shared test oracle (`knownFibResults`) with reference values from F(0) through F(1000). The oracle below is verbatim from `internal/fibonacci/fibonacci_test.go` except for the truncated F(1000) literal; the `TestFibonacciCalculators` body that follows it is abridged (identifiers renamed, `ctx`/`opts` set-up elided).

```go
var knownFibResults = []struct {
    n      uint64
    result string
}{
    {0, "0"}, {1, "1"}, {2, "1"}, {10, "55"}, {20, "6765"},
    {50, "12586269025"},
    {64, "10610209857723"},           // Power of 2
    {92, "7540113804746346429"},
    {93, "12200160415121876738"},     // Max uint64
    {94, "19740274219868223167"},     // First overflow uint64
    {30, "832040"},
    {40, "102334155"},
    {100, "354224848179261915075"},
    {128, "251728825683549488150424261"},                            // Power of 2
    {256, "141693817714056513234709965875411919657707794958199867"}, // Power of 2
    {1000, "43466557686937456435688527..."},  // truncated here; 209 digits in source
}

func TestFibonacciCalculators(t *testing.T) {
    calculators := map[string]Calculator{
        "FastDoubling": MustNewCalculator(&FastDoublingCalculator{}),
        "MatrixExp":    MustNewCalculator(&MatrixExponentiationCalculator{}),
        "FFTBased":     MustNewCalculator(&FFTBasedCalculator{}),
    }
    for name, calc := range calculators {
        t.Run(name, func(t *testing.T) {
            t.Parallel()
            for _, tc := range knownFibResults {
                t.Run(fmt.Sprintf("N=%d", tc.n), func(t *testing.T) {
                    t.Parallel()
                    expected := new(big.Int)
                    expected.SetString(tc.result, 10)
                    got, err := calc.Calculate(ctx, nil, 0, tc.n, opts)
                    if err != nil {
                        t.Fatalf("Unexpected error: %v", err)
                    }
                    if got.Cmp(expected) != 0 {
                        t.Errorf("Expected: %s\nGot: %s",
                            expected.String(), got.String())
                    }
                })
            }
        })
    }
}
```

Key conventions:

- All three calculators (Fast Doubling, Matrix Exponentiation, FFT-Based) run against the same oracle
- Subtests are named `N=<value>` for clear identification in failure output
- `t.Parallel()` is used at both the calculator and individual test case level
- Edge cases include F(0), F(1), powers of 2 (N=64, 128, 256), and uint64 overflow boundaries (N=92, 93, 94)

## Golden File Tests

Golden file testing validates all calculators against precomputed Fibonacci values stored in JSON.

| File | Purpose |
|------|---------|
| `internal/fibonacci/testdata/fibonacci_golden.json` | Canonical golden data (**26** N and result pairs, `N <= 200,000`) |
| `cmd/generate-golden/main.go` | Generator tool for rebuilding golden data |
| `internal/fibonacci/fibonacci_golden_test.go` | Validates all 3 calculators against golden data |
| `internal/cli/goldens_test.go` | Golden tests for CLI output formatting |

The golden file is a JSON array of `{"n": <uint64>, "result": "<decimal string>"}` entries. The test loads it, then runs each calculator against every entry with `t.Parallel()`.

### Regeneration

```bash
go run ./cmd/generate-golden/
```

This rebuilds `fibonacci_golden.json` from `fibBig` — a standalone iterative
`math/big` oracle carried by `cmd/generate-golden/main.go`, deliberately **not**
the library's own calculators. `cmd/generate-golden/doc.go` spells out why:
regenerating the ground truth with the code under test would make every golden
assertion a tautology. Do not collapse `fibBig` into `fibonacci.calculateSmall`.

### CLI Output Goldens

The CLI package has separate golden tests (`goldens_test.go`) that validate exact output formatting. They call `ui.InitTheme(false)` and strip escape codes with `testutil.StripAnsiCodes()`. Note that `false` does **not** disable colors: `InitTheme` returns the no-color theme only when its argument is `true` or when `NO_COLOR` is set in the environment; otherwise it installs `DarkTheme` (`internal/ui/themes.go:InitTheme`). Determinism here comes from `StripAnsiCodes`, not from the `false`. Pass `true` if you actually want an uncolored theme.

## Fuzz Testing

Seven (**7**) fuzz targets use Go's built-in fuzzing framework (`testing.F`) — `FuzzFastDoublingMod` was retired alongside `modular.go` / `--last-digits` during the 100% binary `"FIBC"` v1 convergence, and **`FuzzNTTMulSqr`** was added in [ADR-0017](adr/0017-hybrid-fermat-ntt-scale-100b.md) to cross-validate the 3-prime 64-bit 5-smooth 4-step NTT engine (`SqrNTTTo` and `MulNTTFinalTo` Direct & Compact) against `math/big`. Read the
next paragraph before reading the table: what these targets buy the project
today is **not** what "fuzz testing" usually means.

> **What actually runs (and what does not).** Two things, since 2026-09-07
> (audit TST-04):
>
> 1. **Every `go test` replays the seed corpus** deterministically, as ordinary
>    subtests. That has always been true, and it is the bulk of what these
>    targets buy day to day.
> 2. **Mutation fuzzing runs via `make fuzz-smoke`**, which fuzzes all
>    seven targets for 30 s each locally (the former weekly `.github/workflows/ci.yml`
>    `cpu-fuzz` job was removed in `e4603dc`). Before 2026-09-07 nothing ever mutated an input: `grep -rn "fuzz"
>    scripts/ Makefile` returned nothing, and the cumulative fuzzing time this
>    repository had ever received was recorded nowhere.
>
> The seed corpus itself was also wrong where it mattered most. Every `bigfft`
> seed sat **below** the FFT threshold, so each replay of `FuzzMul` and
> `FuzzSqr` compared `math/big` against `math/big` — the FFT path those targets
> exist to check was never entered. Seeds are now sized in words relative to
> `defaultFFTThresholdWords`, and a replay covers `fftmul` and `fftsqr` at
> 100 % of statements (`go test -run 'Fuzz(Mul|Sqr)' -coverprofile`).
>
> **No crasher has ever been committed.** Persistent seed files under
> `internal/fibonacci/testdata/fuzz/` are hand-written seeds from commit
> `8810795` (2026-04-18); none is a minimized failure. The first
> scheduled run at 120 s per target found nothing either.

The "Seeds" column below counts inputs replayed by `go test` and, after the
slash, the inputs the fuzzing engine keeps after deduplication (see
[Seed corpus](#seed-corpus-two-sources-no-duplicates)).

| Fuzz Test | Package | Strategy | Input Limit | Seeds (replayed / unique) |
|-----------|---------|----------|-------------|---------------------------|
| `FuzzFastDoublingConsistency` | `internal/fibonacci` | Cross-validates Fast Doubling vs Matrix | n up to **200 000** (raised from 50 000 to exercise the FFT regime) | 14 / 14 |
| `FuzzFFTBasedConsistency` | `internal/fibonacci` | Cross-validates FFT vs Fast Doubling | n up to **200 000** (raised from 20 000) | 6 / 6 |
| `FuzzFibonacciIdentities` | `internal/fibonacci` | Verifies mathematical identities | n up to 10,000 | 11 / 11 |
| `FuzzProgressMonotonicity` | `internal/fibonacci` | Ensures progress is monotonically increasing | n 10 to 20,000 | 4 / 4 |
| `FuzzMul` | `internal/bigfft` | Cross-validates `bigfft.Mul` against `math/big.Int.Mul`. Seeds straddle the crossover: one pair just below it, one pair one word above (`Mul` dispatches to `mulFFT` only when **both** operands exceed `defaultFFTThresholdWords`), one well inside the FFT regime, and one asymmetric pair that must still agree through the non-FFT branch. | operand size up to 32 000 bytes (= 4 000 words) | 8 |
| `FuzzSqr` | `internal/bigfft` | Cross-validates `bigfft.Sqr` against `math/big` squaring, with seeds on both sides of the FFT threshold | operand size up to 32 000 bytes | 7 |
| `FuzzNTTMulSqr` | `internal/bigfft` | Cross-validates `SqrNTTTo` and `MulNTTFinalTo` (Direct & Compact 1-level Karatsuba `N/2`) against `math/big` (`ntt_3p64_test.go`, `ADR-0017`) | 5-smooth lengths across `r0 in {1, 3, 5}` | in-code seeds |

Fibonacci targets live in `internal/fibonacci/fibonacci_fuzz_test.go`;
`bigfft` targets live in `internal/bigfft/fft_fuzz_test.go` (`FuzzMul`, `FuzzSqr`) and `internal/bigfft/ntt_3p64_test.go` (`FuzzNTTMulSqr`).

### Seed corpus: two sources, no duplicates

Seeds come from two places: the `f.Add(...)` calls inside each target, and the
persistent files under `<pkg>/testdata/fuzz/<TargetName>/`. `go test` replays
both. Until 2026-09-23, 12 of the 15 persistent files repeated a value already
passed to `f.Add` in the same target; those duplicates were removed (EVAL-14),
and the former `FuzzFastDoublingMod` seeds were retired alongside `modular.go`.
`internal/bigfft` has no `testdata/fuzz/` directory — `FuzzMul`, `FuzzSqr`, and `FuzzNTTMulSqr` run their in-code seeds.

### Running Fuzz Tests

```bash
go test -fuzz=FuzzFastDoublingConsistency -fuzztime=30s ./internal/fibonacci/
go test -fuzz=FuzzFFTBasedConsistency -fuzztime=1m ./internal/fibonacci/
```

A crasher found this way is written into `testdata/fuzz/<Target>/` in the
working tree, which is how it would become a committed regression test — that
has not happened yet.

Two reference sessions, 2026-09-04, go1.27.0 windows/amd64, 24 fuzzing workers
(the count `go test` reports on this host). They are the only fuzzing figures
this repository has; nothing is archived, and no gate reproduces them:

| Session (`-run '^$' -fuzz=… -fuzztime=60s`) | Execs | Average rate | New interesting | Crashers |
|---|---|---|---|---|
| `^FuzzFastDoublingConsistency$` (`./internal/fibonacci/`) | 2 721 860 | ≈45 000/s | 196 (baseline 14 → total 210) | 0 |
| `^FuzzMul$` (`./internal/bigfft/`) | 14 312 701 | ≈240 000/s | 30 (baseline 5 → total 35) | 0 |

Sizing, from those averages: one 10-minute session on this host is ~2.7×10⁷
mutations for `FuzzFastDoublingConsistency`, ~1.4×10⁸ for `FuzzMul` — the
instantaneous rate swings by an order of magnitude between 3-second samples, so
treat these as budgeting figures, not throughput guarantees. Two caveats. The
`FuzzMul` rate reflects a fuzzer that overwhelmingly generates *small* operands;
whether that session ever reached the FFT path (both operands past ~14 400
bytes) was **not** instrumented, so do not read those 14 M execs as 14 M FFT
multiplications. And the "new interesting" counts land in the local `GOCACHE`
fuzz cache, not in the repository — they vanish with `go clean -fuzzcache` and
are not shared between contributors.

### Mathematical Identities Verified

`FuzzFibonacciIdentities` checks four properties:

1. **Doubling identity**: `F(2n) = F(n) * (2*F(n+1) - F(n))`
2. **d'Ocagne's identity**: `|F(m)*F(n+1) - F(m+1)*F(n)| = F(n-m)` for n > m
3. **Cassini's identity**: `F(n-1)*F(n+1) - F(n)^2 = (-1)^n`
4. **Addition identity**: `F(m+n) = F(m)*F(n+1) + F(m-1)*F(n)`

These provide independent verification without comparing two calculator implementations.

Each fuzz target seeds its own corpus of interesting values (e.g. `FuzzFastDoublingConsistency`: 0, 1, 2, 10, 50, 92, 93, 100, 500, 1000, 5000, 50000, 100000, 150000) to guide the fuzzer toward productive exploration. Absent a fuzzing run, those values are simply the regression inputs the target executes on every `go test`.

## Architecture-Layering Gate

`internal/arch_test.go` is a runtime sentinel over the whole import graph. It
gates the test run, not the build: the `internal` package has no non-test Go
file (`go list -f '{{.GoFiles}}' ./internal/` → `[]`), so `go build ./...` never
compiles it and stays green even with a violation in place. One
`go list -f '{{.ImportPath}}{{range .Imports}} {{.}}{{end}}' github.com/agbruneau/Fib/CPU/...`
gives every package's direct imports (production code only — `_test.go` files
are excluded), and the test checks them against `allowedImports`, an allowlist
that names every package of the module and every internal package it may
import. It fails on:

- an import the allowlist does not name for that package;
- a package the allowlist does not classify;
- a listed edge or package that no longer exists, so the list stays the exact
  graph drawn in [`dependency-graph.md`](architecture/dependency-graph.md).

Adding an arrow is therefore an edit to `allowedImports`, visible in review.
The six forbidden-import rules it replaced on 2026-10-10 (ADR-0014 D4) forbade
only what they named; their rationales (APP-10, STR-04, ARC-01, ARCH-02) are
kept as comments on the allowlist entries concerned. Checked by mutation: an
allowlist with one edge removed, one package removed and one stale edge added
fails with one message for each.

## Panic-Contract Tests

`internal/bigfft` distinguishes two panic classes :

- **Pre-conditions** (operand-size mismatches): documented and exercised
  by `TestFermatPanicSites` (`fermat_panic_test.go`). The four entry
  points convert these to errors via the `recover()` handlers.
- **Post-conditions** (algorithmic invariants like
  `"unexpected carry after normalization"`): re-propagated via
  `panic(r)` so genuine bugs are not silently coerced into opaque
  errors. `TestFermatPostConditionPanicClassifier` and
  `TestMulRepanicsOnPostCondition` guard the sentinel list and the
  classifier behaviour. See [`docs/adr/0002-recover-strategy.md`](adr/0002-recover-strategy.md).

## Property-Based Testing (gopter)

Property-based testing uses `github.com/leanovate/gopter` to verify mathematical properties with randomly generated inputs.

File: `internal/fibonacci/fibonacci_property_test.go`

Four properties are verified:

| Test | Property | Input range | Calculators |
|------|----------|-------------|-------------|
| `TestCassinisIdentity_PropertyBased` | `F(n-1)*F(n+1) - F(n)^2 = (-1)^n` | n in [1, 25000] | all 3 |
| `TestRecurrenceRelation_PropertyBased` | `F(n) = F(n-1) + F(n-2)` | n in [2, 25000] | all 3 |
| `TestDoublingIdentity_PropertyBased` | `F(2n) = F(n) * (2*F(n+1) - F(n))` | n in [1, 12500] | all 3 |
| `TestGCDIdentity_PropertyBased` | `GCD(F(m), F(n)) = F(GCD(m, n))` | m, n in [1, 5000] | Fast Doubling only |

### Cassini's Identity

The primary property tested is Cassini's Identity:

```
F(n-1) * F(n+1) - F(n)^2 = (-1)^n
```

This identity holds for all positive integers and provides a correctness guarantee independent of any reference implementation.

```go
parameters := gopter.DefaultTestParameters()
parameters.MinSuccessfulTests = 100
properties := gopter.NewProperties(parameters)

for _, calculator := range calculators {
    properties.Property(
        calculator.Name()+" satisfies Cassini's Identity",
        prop.ForAll(func(n uint64) bool {
            // Calculate F(n-1), F(n), F(n+1)
            // Verify: F(n-1)*F(n+1) - F(n)^2 == (-1)^n
        }, gen.UInt64Range(1, 25000)),
    )
}
```

- **MinSuccessfulTests**: 100 per property per calculator (300 per three-calculator property)
- **Input range**: n from 1 to 25,000
- **All 3 calculators** verified independently (the GCD identity runs on Fast Doubling alone — it tests a mathematical property, not cross-implementation consistency)

## Benchmark Testing

Benchmarks measure algorithm performance across input sizes, reporting wall-clock time and memory allocations.

### Running Benchmarks

```bash
go test -bench=. -benchmem ./internal/fibonacci/
go test -bench='BenchmarkFibonacci/FastDoubling' -benchmem -run='^$' ./internal/fibonacci/
go test -bench='BenchmarkFibonacci/(FastDoubling|MatrixExp|FFTBased)' -benchmem -run='^$' ./internal/fibonacci/
go test -bench=BenchmarkFibonacci -benchtime=5x ./internal/fibonacci/
go test -bench=BenchmarkCacheImpact -benchmem ./internal/fibonacci/
```

`internal/fibonacci` defines eight benchmark functions: `BenchmarkFibonacci`
(subtests `FastDoubling`, `MatrixExp`, `FFTBased`),
`BenchmarkCacheImpact`, `BenchmarkCacheHitRate`, `BenchmarkSmartSquareSmall` /
`Medium` / `Large`, `BenchmarkSmartSquareVsSmartMultiply`, and
`BenchmarkGMPCalculator` (build tag `gmp`) — there is no `BenchmarkFastDoubling`
function; target subtests via the `BenchmarkFibonacci/...` patterns above. For
a benchstat-comparable run against `docs/audits/bench-baseline.txt`, reuse the
baseline's own flags and write elsewhere:

```bash
go test -bench='BenchmarkFibonacci/(FastDoubling|MatrixExp|FFTBased)/(100K|1M|10M)$' \
    -benchmem -run='^$' -count=1 -benchtime=1x ./internal/fibonacci/ > /dev/null
go test -bench='BenchmarkFibonacci/(FastDoubling|MatrixExp|FFTBased)/(100K|1M|10M)$' \
    -benchmem -run='^$' -count=8 -benchtime=3x ./internal/fibonacci/ > new.txt
benchstat docs/audits/bench-baseline.txt new.txt
```

Do **not** use `make bench-baseline` for this: that target *overwrites*
`docs/audits/bench-baseline.txt` (`Makefile`, cible `bench-baseline`), destroying the reference
you meant to compare against. Run it only when deliberately refreshing the
baseline. `make bench-versioned` is the non-destructive snapshot target — it
writes to `build/bench/snapshot-*.txt` (`Makefile`, cible `bench-versioned`), though with
`-count=3 -benchtime=2s` it is not flag-comparable to the baseline.

Benchmarks are organized as nested subtests (`Calculator/Size`), testing F(1M) and F(10M) across all three calculators. Each uses `b.ReportAllocs()` and `b.ResetTimer()` for accurate measurement.

### Profiling

```bash
go test -cpuprofile=cpu.prof -bench='BenchmarkFibonacci/FastDoubling' -run='^$' ./internal/fibonacci/
go tool pprof cpu.prof

go test -memprofile=mem.prof -bench='BenchmarkFibonacci/FastDoubling' -run='^$' ./internal/fibonacci/
go tool pprof mem.prof

go test -trace=trace.out -bench='BenchmarkFibonacci/FastDoubling' -run='^$' ./internal/fibonacci/
go tool trace trace.out
```

## Mock Generation

The project currently uses hand-written mocks and spies. There is no `mockgen`
wiring in the codebase: no `//go:generate mockgen ...` directives, no
`mocks/` directories, and no dependency on `go.uber.org/mock`. The previous
`make generate-mocks` / `make install-mockgen` Makefile targets were removed
because they produced no output.

If mockgen is later required, re-introduce the Makefile targets together
with the first `//go:generate mockgen` directive.

### Spy-Based Testing

In addition to generated mocks, the orchestration package uses hand-written spy implementations for focused integration tests:

```go
type SpyCalculator struct {
    capturedOpts fibonacci.Options
}

func (s *SpyCalculator) Calculate(ctx context.Context,
    progressChan chan<- progress.ProgressUpdate,
    calcIndex int, n uint64, opts fibonacci.Options) (*big.Int, error) {
    s.capturedOpts = opts
    return big.NewInt(55), nil
}
```

This pattern in `orchestration_spy_test.go` verifies that configuration values (such as `StrassenThreshold`) propagate correctly through the orchestration layer.

## Coverage

Two numbers live here and they are not interchangeable.

| | Value | Status |
|---|---|---|
| **Enforced floor** | 90.0 % of statements, module total | Asserted by `make coverage-check`, which delegates to `scripts/check.sh --coverage-only` (`COVERAGE_FLOOR=90.0`), by `scripts/check.ps1` and by the CI `cpu-gate` job on Ubuntu and Windows. Raised from 80 % on 2026-09-23 (EVAL-12). Below it, the gate fails. |
| **Last measured** | **92.0 % (Windows) / 92.0 % (WSL2)** of statements, module total | Dated `2026-12-28` (`go1.27.5`, `v2.0.0`, **24 packages / 50 edges**, `internal/fibc` `96.5 %`, `internal/oracle` `95.7–95.8 %`, `internal/bigfft` `94.4–94.5 %`). Prior readings: 93.9 % Win / 93.8 % WSL2 (`2026-12-23`), 93.4 % Win / 93.3 % WSL2 post-[ADR-0017](adr/0017-hybrid-fermat-ntt-scale-100b.md) (`2026-12-15`), 93.1 % WSL2 / 93.3 % Win at `5b93e9a` (`2026-12-08`), 94.3 % on 2026-11-07 (`642e7ae`), 96.0 % on 2026-10-11 (`0590ab8`). Nothing enforces the slack above 90 % before the gate reacts. |

Read the 92.0 % figures against [Coverage blind spots](#coverage-blind-spots-a5-08)
below: they count no e2e subprocess path and no GMP backend, so they measure
what the instrumentation can see, not all shipped code.

That reading came from the same two commands `check.sh --coverage-only` runs
internally, so reproducing it needs neither `make` nor bash — a plain Go
toolchain on any host, PowerShell included, gives the same number:

```bash
go test -coverprofile=coverage.out ./...   # regenerate the profile
go tool cover -func=coverage.out           # per-function; the LAST line is the module total
```

`coverage.out` is gitignored (`.gitignore`, the anchored `/coverage.*` glob), so
regenerating it does not dirty the tree. The other recipes:

```bash
go tool cover -html=coverage.out -o coverage.html   # visual report
go test -cover ./...                                # per-package summary, no profile
make coverage                                       # both of the above; requires make
```

The HTML report (`coverage.html`) highlights tested and untested code paths. Focus areas: algorithm implementations, output formatting, error handling paths, and configuration parsing.

> **Dated, not frozen (A5-04, amended 2026-09-04)** — The original directive
> banned *any* percentage from this document, to stop a hard-coded figure from
> rotting. It over-corrected: the reader could not tell 80.1 % from 96.6 %, and
> the only sanctioned way to find out (`make`, `check.sh`) needs bash or WSL,
> which the Windows reader this repo targets does not have. The rule now
> matches how this document treats every other measurement: **quote the figure
> with its date, host and command, and re-date it when you re-run.** What stays
> banned is a bare percentage with no provenance, and reading a measurement as
> a commitment — `scripts/check.sh` is still the single source of the
> *enforced* number, and it asserts 90 % (80 % until 2026-09-23), not 96.6 %.

### Coverage blind spots (A5-08)

Two categories of code are intentionally not reflected in the standard `coverage.out` totals:

1. **E2E subprocess paths** — The e2e tests (`test/e2e/`) build and execute the `fibcalc` binary as a subprocess (black-box). The `go test` coverage instrumentation does not see code run in a separate process, so these packages are reported as `[no statements]` and the CLI paths the e2e suite exercises are **not** counted in the module total. Measuring them would require building the binary with `go build -cover` (Go 1.20+) and aggregating the per-run profiles emitted to `GOCOVERDIR`. This is **not** wired up today — it is a known, documented limitation.
2. **GMP backend** — `internal/fibonacci/calculator_gmp.go` is guarded by `//go:build gmp` and requires CGO plus `libgmp`. It is **not** built by default, so it reports **0 %** on hosts without GMP. Validate it on a host with `libgmp-dev` installed and the `gmp` build tag enabled — e.g. WSL: `wsl go test -tags gmp -race ./internal/fibonacci/`. Since 2026-07 `scripts/check.sh` runs this automatically (step `3b`, hard) whenever the libgmp headers are present (`/usr/include/gmp.h` or the Debian/Ubuntu multiarch path), and SKIPs otherwise; the `.devcontainer/` image also ships libgmp.

### generate-golden is sparsely covered (A5-09)

`cmd/generate-golden` is the **dev-time** oracle that regenerates the golden
corpus; it is outside the production execution path. Its `main` is deliberately
left uncovered, which costs the package **11.8 points** against the module total:
**82.5 %** vs 94.3 % (`go test -count=1 -cover ./cmd/generate-golden/`,
re-read 2026-11-07; 87.9 % vs 96.0 % on 2026-09-23). `main` is at 0.0 %, `run`
at 85.2 % (90.5 % on 2026-09-23) and `fibBig` at 100.0 % (`go tool cover -func`).
So the package sits *below* the module total; it clears the old 80 % floor on its
own and would not clear the 90 % one.
**Exclude it from any per-package coverage floor** regardless — the floor
applies to the **module total** only (see `make coverage-check`, A5-10).

## End-to-End Testing

Files: `test/e2e/cli_e2e_test.go`, `test/e2e/extended_e2e_test.go`

E2E tests build the actual binary and execute it as a subprocess, verifying complete program behavior including flag parsing, output formatting, and exit codes. Tests set `NO_COLOR=1` for deterministic output.

The binary is built **once per package** by `buildBinary(t)`, guarded by a
`sync.Once`, into `os.TempDir()` under the fixed name `fibcalc_e2e_test`
(`.exe` on Windows) — not into a per-test `t.TempDir()`. Individual tests only
call `buildBinary(t)`:

```go
func TestCLI_E2E(t *testing.T) {
    t.Parallel()
    skipShortE2E(t)          // heavy build+subprocess test: skipped under -short
    binPath := buildBinary(t) // sync.Once; shared across the package

    tests := []struct {
        name     string
        args     []string
        wantOut  string // substring match (case-insensitive)
        wantCode int
    }{
        {"Basic Calculation", []string{"-n", "10", "-c"}, "F(10) = 55", 0},
        {"Help", []string{"--help"}, "usage", 0},
        // ... "All Algorithms Comparison", "Quiet Mode", "Very Short Timeout",
        //     "Invalid N Zero", "Large N", "Version Flag"
    }
    // Execute binary for each case with NO_COLOR=1, validate output and exit code
}
```

```bash
go test -v ./test/e2e/
```

## Local Validation Guardrails (A5-02 + A5-10)

Since 2026-09-07 (audit PRO-01 / ADR-0012 D1), the local quality gates
([`../scripts/check.ps1`](../scripts/check.ps1) / [`../scripts/check.sh`](../scripts/check.sh)
and root [`../../scripts/check.ps1`](../../scripts/check.ps1) /
[`../../scripts/check.sh`](../../scripts/check.sh) / [`../../Makefile`](../../Makefile))
enforce `-race -shuffle=on -count=1`, lint, the 90% coverage floor, and `govulncheck`
*(the former `.github/workflows/ci.yml` workflow covering `cpu-gmp`, `cpu-cross-build`,
`cpu-arm64`, `cpu-docker`, and `cpu-fuzz` was removed in `e4603dc`)*. The local
guardrails below are the authoritative gate before pushing:

| Guardrail | Role |
|---|---|
| `scripts/check.ps1` / `scripts/check.sh` | One-shot pre-commit aggregator (build + vet + `-race` tests + lint + 90% coverage floor + `govulncheck`). `check.ps1` supports both Windows PowerShell 5.1 and PowerShell 7+ (requires `-race` by default unless `-AllowNoRace` is passed); `check.sh` requires **bash**, not plain POSIX `sh` (its shebang is `#!/usr/bin/env bash`, and it uses `${BASH_SOURCE[0]}` to resolve `SCRIPT_DIR`), and adds step `1b` (zero AVX-512 `zmm` check + `PROTO-04` witness) and step `3b` (`-tags gmp` when libgmp headers are present). In both, lint and `govulncheck` are **hard** steps (GATE-01) |
| `make coverage-check` | Fails the run if **total** module coverage drops below 90 % (A5-10, EVAL-12) |
| `make test-win` | Full test run **without** `-race` (Windows / no-CGO hosts) |
| `make test` | Full test run **with** `-race`, requires CGO/gcc (run via WSL or a Linux/macOS host on Windows) |

Run the appropriate `scripts/check.*` (or the underlying `make` targets) locally before committing so issues are caught before the remote CI gate runs.

**Pre-commit guardrails replay fuzz seeds without `-fuzz`.** The seven fuzz
targets enter the standard `go test` runs as replayed seed inputs
described in [Fuzz Testing](#fuzz-testing); bounded mutation fuzzing runs via
`make fuzz-smoke` locally and in the weekly CI `fuzz` job.

On Windows hosts without gcc, the `-race` run is executable via WSL (`wsl go test -race ./...`); with MinGW installed it runs natively (and `scripts/check.ps1` enables `-race` automatically when `gcc` is on `PATH`).

Re-run [`../scripts/check.ps1`](../scripts/check.ps1) or [`../scripts/check.sh`](../scripts/check.sh) (`go test -race -shuffle=on -count=1 ./...`) locally across Ubuntu/WSL and Windows rather than trusting a dated reading *(the former `.github/workflows/ci.yml` push/PR matrix was removed in `e4603dc`)*.

## Test Organization

The table lists key test files per package; it is **not exhaustive** (`internal/fibonacci` alone contains 36 `_test.go` files as of 2026-08-07 — recount with `ls internal/fibonacci/*_test.go | wc -l` rather than trusting this figure).

| Package | Key Test Files | Testing Approach |
|---------|---------------|-----------------|
| `internal` | `arch_test.go`, `audit_ids_test.go`, `invariants_test.go` | Exact 24/50 DAG allowlist, audit-ID AST resolution (`docs/audits/INDEX.md`), repository hygiene/safety/Markdown/Dockerfile-Makefile parity invariants (+ negative witnesses) |
| `internal/fibonacci` | `fibonacci_test.go`, `fibonacci_golden_test.go`, `fibonacci_fuzz_test.go`, `fibonacci_property_test.go`, `fibonacci_strassen_test.go`, `fibonacci_edge_test.go`, `list_test.go`, `lucas_test.go`, `fastdoubling_test.go`, `state_cache_test.go`, `ntt_integration_test.go`, `goroutine_leak_test.go`, `registry_test.go`, `strategy_test.go` | Unit, golden, fuzz, property-based, Lucas `L(N)` & `pair`, Strassen & `knownFibDet`/`isFibSymMatrix` correctness, streaming lists/ranges, NTT Direct/Compact & `TestCompactModeReachableAt100B` integration (`ADR-0017`), goroutine leak guards, state/arena/bump cache guardians, calculator registry, strategy selection |
| `internal/fibc` | `fibc_test.go`, `lucc_test.go`, `merkle_boundary_test.go`, `scientific_words_test.go` | Canonical `"FIBC"` v1 & `"LUCC"` v1 binary codec, header validation, `256 KiB` 4×-unrolled `StreamWriter` (`0 unsafe`), RFC 6962 Merkle, `sci61` & $O(1)$ `FormatScientific`/`AppendScientificWords` (`0 allocs/op` Stage 1 + exact Stage 2 fallback), 32/64-bit limbs, multi-frame & mixed `pair` round-trip |
| `internal/oracle` | `oracle_test.go`, `lucas_test.go`, `compare_test.go`, `ed25519_test.go` | `TitanCert v1/v1.1/v1.2` cryptographic attestation, Lucas/Pell identity, Binet 832b, `M1`/`M2` + Cassini, Merkle RFC 6962 `16 MiB`, Ed25519 opt-in, `CompareCerts` |
| `internal/fibonacci/memory` | `arena_test.go`, `arena_fallback_test.go`, `budget_test.go`, `gc_control_test.go` | `~2.66×` bump arena allocation, heap-fallback pre-sizing, piecewise memory-budget pre-flight estimation (`nttBudgetKneeBytes`), monotone GC controller |
| `internal/bigfft` | `fft_precision_test.go`, `fft_parallel_test.go`, `fermat_recursive_test.go`, `fft_cache_test.go`, `fft_cache_shape_test.go`, `ntt_primes_test.go`, `ntt_3p64_test.go`, `ntt_kernels_asm_test.go`, `cancel_test.go`, `fft_poly_pool_leak_test.go`, `pool_test.go`, `fermat_test.go`, `bump_test.go` | Unit, precision, parallel correctness, recursive negacyclic Fermat (`> 704` words), 3-prime 64-bit 5-smooth 4-step NTT + `FuzzNTTMulSqr` (`ADR-0017`), ASM vs ref parity & benchmarks (`ADR-0018`), mid-flight cancellation, `!race` pool-leak/0-alloc guards, pool recycling (`largeWordPools`, `PurgeLargeWordPools`), bump allocator (`DiscardBumpAllocator`), domain-separated FFT cache (`REV-14`) |
| `internal/cli` | `output_test.go`, `ui_test.go`, `goldens_test.go`, `presenter_test.go` | Unit, golden output, result presentation |
| `internal/tui` | `model_test.go`, `bridge_test.go`, `header_test.go`, `chart_test.go`, `metrics_test.go`, `sparkline_test.go`, `footer_test.go`, `logs_test.go`, `keymap_test.go`, `cli_flags_test.go` | Unit, sub-model testing, message handling |
| `internal/orchestration` | `orchestrator_test.go`, `orchestration_spy_test.go`, `calculator_selection_test.go` | Integration, spy-based config propagation, calculator selection |
| `internal/calibration` | `calibration_test.go`, `calibration_profile_paths_test.go`, `adaptive_test.go`, `microbench_test.go`, `profile_test.go`, `io_test.go` | Unit, profile path resolution, micro-benchmark validation, profile I/O |
| `internal/config` | `config_test.go`, `env_overrides_test.go`, `env_parsing_test.go`, `validation_test.go`, `env_test.go` | Unit, flag/env overrides, parsing, validation |
| `internal/apperrors` | `errors_test.go`, `handler_test.go` | Unit, exit code mapping |
| `internal/metrics` | `indicators_test.go` | Performance indicators (throughput, O(1) properties) |
| `internal/app` | `app_test.go`, `version_test.go` | Unit, lifecycle |
| `test/e2e` | `cli_e2e_test.go`, `extended_e2e_test.go` | End-to-end binary testing |
| `cmd/fibcalc` | `main_test.go` | Entry point smoke test |
| `cmd/generate-golden` | `main_test.go` | Golden generator validation |

## Strassen Algorithm Testing

File: `internal/fibonacci/fibonacci_strassen_test.go`

Tests for the Strassen matrix multiplication optimization:

| Test | Description |
|------|-------------|
| `TestStrassenConfiguration` | Verifies `Options.StrassenThreshold` is correctly accepted and applied |
| `TestStrassenThresholdEffect` | Tests that different threshold values produce correct results |
| `TestStrassenOptionsPrecedence` | Tests that `Options.StrassenThreshold` overrides the global default set by `SetDefaultStrassenThreshold()` |

```bash
go test -v -run TestStrassen ./internal/fibonacci/
```

## Fermat Arithmetic Testing

File: `internal/bigfft/fermat_test.go`

Tests for the Fermat ring arithmetic used by the FFT subsystem:

- Squaring vs multiplication equivalence (`x*x == x^2`)
- Edge cases: zero, one, maximum word values
- Size boundary testing around `smallMulThreshold`
- Modular reduction correctness

```bash
go test -v -run TestFermat ./internal/bigfft/
```

## Concurrency Testing

Several tests specifically target concurrent behavior:

- **Race detector**: Local `make test` runs `-race` to detect data races (requires CGO)
- **Context cancellation**: `TestContextCancellation` verifies that `FastDoubling` and `MatrixExp` respond to `context.WithTimeout` within 50ms for N=100M (`FFTBased` is not in the test's calculator map). Cancellation is **coarse-grained** (checked between doubling steps and between the 3 FFT products); fine-grained cancellation *inside* a single giant FFT multiplication remains deferred — see [`docs/adr/0006-fft-recursion-cancellation.md`](adr/0006-fft-recursion-cancellation.md) (the `FFTContext` opt-in API that carried this trajectory was removed from the tree on 2026-07-11, addendum ADR-0004 §B1).
- **Concurrent GC control**: `TestGCController_ConcurrentBeginEnd_RestoresOriginal` (`internal/fibonacci/memory/gc_control_test.go`) verifies the package-level refcount (`gcGlobalMu`/`gcActiveDepth`/`gcSavedPercent`) keeps GC disabled while any sibling calculator runs and restores the real `GOGC` exactly once — see [`docs/adr/0005-gc-control-concurrent.md`](adr/0005-gc-control-concurrent.md).
- **Progress monotonicity**: `FuzzProgressMonotonicity` (`internal/fibonacci/fibonacci_fuzz_test.go`) and `TestProgress_MonotonicLargeN` (`internal/progress/progress_test.go`) validate that reported progress never decreases
- **Parallel FFT tests**: `fft_parallel_test.go` validates thread safety of the FFT subsystem under concurrent load

## TUI Testing

The TUI package is tested using the Bubble Tea model-update-view pattern. Tests create models, send messages, and assert on state without a real terminal.

```go
func newTestModel(t *testing.T) Model {
    t.Helper()
    ctx := context.Background()
    cfg := config.AppConfig{N: 1000, Timeout: time.Minute}
    m := NewModel(ctx, nil, cfg, "v0.1.0", nil)
    t.Cleanup(m.cancel)
    return m
}
```

Each sub-model (header, chart, metrics, logs, footer) has its own test file validating rendering and state transitions independently.

## Writing New Tests

### Guidelines

1. Follow the table-driven pattern with subtests and descriptive names
2. Use `t.Parallel()` for independent subtests
3. Add golden file entries for new algorithms (regenerate with `go run ./cmd/generate-golden/`)
4. Write fuzz tests for cross-validation between algorithms — knowing that on per-commit gates a new target runs its seed corpus (`make fuzz-smoke` and the weekly CI `fuzz` job run mutation fuzzing; see [Fuzz Testing](#fuzz-testing)), so choose seeds that are worth running as fixed regression cases
5. Run with `-race` during development
6. Use `-short` to skip slow tests during rapid iteration
7. Test context cancellation for any long-running computation

### Adding a New Algorithm Test

When implementing a new `CoreCalculator` (the exported interface in `internal/fibonacci/calculator.go`):

1. Add the calculator to `knownFibResults` tests in `fibonacci_test.go`
2. Add it to the golden file test in `fibonacci_golden_test.go`
3. Add a cross-validation fuzz test against an existing algorithm
4. Add it to the Cassini's Identity property-based test
5. Add benchmark entries in `BenchmarkFibonacci`
6. Register it in `NewDefaultFactory()` in `registry.go`

## Cross-References

- [Architecture](architecture/README.md) for package structure and interface definitions
- [PERFORMANCE.md](PERFORMANCE.md) for benchmark reference data and profiling guidance
- [algorithms/](algorithms/) for detailed algorithm documentation

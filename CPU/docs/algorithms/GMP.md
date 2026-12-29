# GMP-Based Calculator

## Overview

The GMP-based calculator utilizes the [GNU Multiple Precision Arithmetic Library (GMP)](https://gmplib.org/) to perform Fibonacci calculations, delegating every arithmetic operation to GMP's C/assembly routines instead of Go's `math/big`. Whether that wins is measured at two sizes only, on one host — see [Performance](#performance) below. Until 2026-09-23 the type comment in `calculator_gmp.go` asserted an advantage above N = 100,000,000 and a CGO-overhead penalty below it; it now states only what the measurement shows. The measurement stops at N = 10,000,000, so it tests neither former claim directly, and at the sizes it covers it does not show the penalty.

This implementation uses **Takahashi's 2-squaring Fast Doubling** recurrence (adopted across the pure-Go and GMP calculators in `v5.1.0`, `PERF-09` / `PERF-11`, and parallelized on `a²`/`c²` in `ADR-0016`), as a dedicated loop over GMP `mpz` integers:

- It does **not** use `DoublingFramework`, `AdaptiveStrategy`, `CalculationState`, or `CalculationArena`. `CalculateCore` (`internal/fibonacci/calculator_gmp.go:CalculateCore`) consumes the leading MSB bits in pure `uint64` registers via `advanceUint64Prefix` (skipping the first 6–7 CGO iterations), then runs a self-contained MSB→LSB loop over the remaining bits of `n`.
- Each interior bit executes `(*gmpTakahashiState).takahashiStep` (2 squarings per bit on `(a, c) = (F(k), F(k-1))`, parallelizing `a²` and `c²` on disjoint `mpz_t` buffers via `executeParallel2` when `runtime.GOMAXPROCS(0) > 1` and operand bit length exceeds `opts.ParallelThreshold`, with `*gmp.Int` pointer rotation — zero `.Set()` limb copies), and the final bit `i == 0` executes `takahashiFinalStep` (1 multiplication for both even and odd `n`), matching `mpz_fib_ui`'s asymptotic operation count while retaining per-bit `ctx.Done()` cancellation and progress reporting.

## Requirements

To use this calculator, you must have the GMP library and its development headers installed on your system.

### Installation

**Ubuntu/Debian:**
```bash
sudo apt-get install libgmp-dev
```

**macOS (via Homebrew):**
```bash
brew install gmp
```

**Fedora/Red Hat:**
```bash
sudo dnf install gmp-devel
```

**Windows:**
Requires MinGW or WSL with libgmp installed.

## Compilation

Because this implementation relies on CGO and an external C library, it is hidden behind a build tag (`gmp`) to prevent build failures on systems without GMP.

```bash
# Build with GMP support
go build -tags gmp -o fibcalc ./cmd/fibcalc
```

## Auto-Registration

When built with `-tags=gmp`, the GMP calculator auto-registers itself via an `init()` function:

```go
//go:build gmp

func init() {
    taggedRegistrations = append(taggedRegistrations, RegisterGMPCalculator)
}
```

`NewDefaultFactory()` applies every entry of `taggedRegistrations` after the three built-ins, so in a `-tags gmp` build each factory — including the one `app.New` builds — offers `"gmp"`: `fibcalc -algo gmp` works and `-algo all` compares four calculators. Until 2026-09-23 the `init()` registered into a private factory nothing read, and the CLI refused `-algo gmp` even with the tag (EVAL-23).

## Usage

### Go API

```go
// "gmp" is registered only when built with -tags=gmp
factory := fibonacci.NewDefaultFactory()
calc, err := factory.Get("gmp")
if err != nil {
    // built without the gmp tag
}
// nil progress channel disables progress reporting; to receive updates,
// pass a chan<- progress.ProgressUpdate (package internal/progress)
result, err := calc.Calculate(ctx, nil, 0, 100_000_000, fibonacci.Options{})
```

### Running Tests with GMP

```bash
# Run all tests with GMP support
go test -tags=gmp -v ./internal/fibonacci/

# Run benchmarks with GMP
go test -tags=gmp -bench=BenchmarkGMP -benchmem ./internal/fibonacci/

# Compare GMP vs native algorithms (native paths are sub-benchmarks of BenchmarkFibonacci)
go test -tags=gmp -bench='Benchmark(Fibonacci|GMPCalculator)' -benchmem -run='^$' ./internal/fibonacci/
```

`BenchmarkGMPCalculator` (`calculator_gmp_test.go`) runs n = 1,000,000 and
10,000,000 through the same `Calculator` wrapper and harness (`runBenchmark`) as
`BenchmarkFibonacci`, so `GMPCalculator/1M` and `FastDoubling/1M` measure the
same work (aligned on 2026-09-23, EVAL-07; before that the two shared no N).

## Performance

### 2026-12-08 / 2026-12-15 Scale Reference (`1M..10B`, 24 threads, `ADR-0016` / `ADR-0017`)

On the 24-thread Intel Core Ultra 9 275HX reference station (`WSL2` vs native `Windows 11`, `0 CU`, PGO CLI), parallel `GMPCalculator` (`executeParallel2` on `a²`/`c²`, `1..2` concurrent GMP threads) compares as follows against multi-core pure-Go `FastDoubling` (all 24 threads via `internal/bigfft`):

| $N$ | `wsl-gmp -d` (C/asm, 2-way sqrs) | `wsl-fast -d` (pure Go, 24T) | `win-fast -d` (pure Go, 24T) |
|---:|---:|---:|---:|
| `1,000,000` | **1.62 ms** | 3.00 ms | 2.60 ms |
| `10,000,000` | 18.08 ms | 14.74 ms | **13.31 ms** |
| `100,000,000` | 270.32 ms | 81 ms (`ADR-0017`) | **69 ms** (`ADR-0017`) |
| `1,000,000,000` | 3,147.92 ms | 836 ms (`ADR-0017`) | **718 ms** (`ADR-0017`) |
| `10,000,000,000` | 36,803.11 ms | 8,781 ms (`ADR-0017`) | **8,130 ms** (`ADR-0017`) |

At `10B`, pure-Go `win-fast` (`8.13 s`) runs **4.53× faster** than `wsl-gmp` (`36.80 s`) because `internal/bigfft` parallelizes FFT/butterfly passes across all 24 threads while `libgmp` executes each `mpz_mul` single-threaded.

### 2026-12-04 Reference (`v5.1.0`, 2 vCPUs, Takahashi on both arms)

Current artifact: `docs/audits/bench-gmp-2026-12.txt` *(archived in Git history — see [`docs/audits/INDEX.md`](../audits/INDEX.md))*
(`PERF-15`, `go1.26.1 linux/amd64`, Intel Xeon 2.30 GHz, `nproc` 2, libgmp
`2:6.3.0+dfsg-2ubuntu6.1`, commit `d861483`, 8 samples × `-benchtime=3x` after
one discarded warm-up pass):

```bash
go test -tags gmp -bench='BenchmarkFibonacci/FastDoubling/(1M|10M)$|BenchmarkGMPCalculator/(1M|10M)$' \
    -benchmem -run='^$' -count=8 -benchtime=3x ./internal/fibonacci/
```

Medians and pairwise Mann–Whitney comparisons from `benchstat`:

| N | `fast` (`math/big`+`bigfft`, `FFTThreshold=220k`) | `gmp` (Takahashi on `ncw/gmp`) | fast ÷ gmp | benchstat, gmp → fast |
|---|---|---|---|---|
| 1,000,000 | 6.007 ms ± 17 % (937.3 KiB, 150.5 allocs) | **3.730 ms ± 7 %** (176.3 KiB, 18 allocs) | 1.61 | +61.06 % (p = 0.000, n = 8) |
| 10,000,000 | 60.30 ms ± 3 % (1,018.3 KiB, 513.5 allocs) | **53.43 ms ± 5 %** (1.657 MiB, 18 allocs) | **1.13** | +12.85 % (p = 0.000, n = 8) |

Switching `GMPCalculator` to Takahashi 2-squaring with pointer rotation cut its
1M time from ~7.2 ms to **3.730 ms** (~−45 %) on this 2-vCPU host while pure-Go
`FastDoubling/10M` closed within **1.13×** of sequential C/assembly GMP (remembering
that `fast` can use both vCPUs while `gmp` is sequential, and `B/op` only tracks
Go heap allocations, not libgmp's `malloc` limbs).

### Direct CGO vs ncw/gmp Evaluation (PERF-11)

During `PERF-11` (`2026-12-04`), direct CGO bindings (`#cgo LDFLAGS: -lgmp`)
calling `C.mpz_fib_ui` and `C.mpz_export` were prototyped and measured on the
same `linux/amd64` 2-vCPU host against `github.com/ncw/gmp v1.0.5`:

- `github.com/ncw/gmp v1.0.5` keeps `i C.mpz_t` unexported and only exposes
  `Bytes()` — neither `mpz_export` nor `mpz_fib_ui` is reachable through it.
- **Direct CGO prototype timings** (measured before reverting `import "C"`):
  - `C.mpz_fib_ui` + `C.mpz_export`: **3.272 ms** (`92,029 B/op`, `6 allocs`) at
    F(1M) and **47.749 ms** (`868,410 B/op`, `4 allocs`) at F(10M) — halving Go
    heap allocations (`180 KiB → 90 KiB` at 1M, `1.74 MiB → 868 KiB` at 10M) by
    writing limbs directly into `[]big.Word`.
  - Direct CGO 3-product doubling: 5.57 ms at F(1M), 66.06 ms at F(10M).
- **Why `github.com/ncw/gmp` was retained in `calculator_gmp.go`**:
  1. **Lint compatibility**: embedding raw `import "C"` directly inside
     `internal/fibonacci/` causes `go tool cgo` to emit two synthesized `unsafe`
     imports (`_cgo_unsafe "unsafe"` and `_ "unsafe"`) and strip the C preamble,
     which triggers `gocritic` (`dupImport` and `uncheckedInlineErr` offset
     errors) under pinned `golangci-lint@v2.15.0 --build-tags=gmp` without
     weakening `.golangci.yml` or adding unapproved `//nolint` suppressions.
  2. **Cancellation & progress**: `C.mpz_fib_ui` is an opaque C call that cannot
     observe `ctx.Done()` or emit progress updates mid-calculation, whereas the
     Takahashi loop over `ncw/gmp` reaches **3.730 ms** @ 1M and **53.43 ms** @
     10M (within ~12–14 % of raw `C.mpz_fib_ui`) while remaining cancellable on
     every bit and preserving progress reporting.

### Historical Reference (2026-09-23, `v5.0.0`)

Earlier artifact: `docs/audits/bench-gmp-2026-09.txt` *(archived in Git history — see [`docs/audits/INDEX.md`](../audits/INDEX.md))*
(EVAL-07). From its header (lines 2–6): `go1.26.1 linux/amd64` under WSL2 Ubuntu on
an Intel Core Ultra 9 275HX, `nproc` 24, libgmp `2:6.3.0+dfsg-2ubuntu6.1`, commit
`751c1cc`, 2026-09-23, five samples per row (`-benchtime=1x`, pre-Takahashi 3-product loops on both sides):

| N | `fast` (`math/big`) | `gmp` | fast ÷ gmp | benchstat, gmp → fast |
|---|---|---|---|---|
| 1,000,000 | 4.037 ms | 3.324 ms | 1.21 | ~ (p = 0.151, n = 5): **no significant difference** |
| 10,000,000 | 31.49 ms | 41.06 ms | 0.77 | −23.31 % (p = 0.008, n = 5): `fast` faster |

What these ratios do and do not measure:

- **Parallel against sequential.** `fast` can parallelize multiplications and
  `internal/bigfft` recurses in parallel; `GMPCalculator` runs on one thread.
  The ratio is elapsed time (on 24 threads in 2026-09, 2 threads in 2026-12), not
  single-core arithmetic efficiency — no CPU time is recorded.
- **Not the same exit.** The `gmp` time includes `gmpToStdBigInt`, one
  `Bytes()` + `SetBytes()` serialize/parse of the result into a `big.Int`; `fast`
  copies out of its arena directly into a `big.Int`.
- **`B/op` is not comparable.** `gmp` reports 176.3 KiB at 1M and 1.657 MiB at
  10M, about twice the byte size of F(n) (F(10M) ≈ 0.87 MB) — consistent with the
  `Bytes()` + `SetBytes` copy above. libgmp allocates its limbs with `malloc`,
  outside the Go heap, where `-benchmem` does not look.
- **Different hosts are not cross-comparable.** The 2026-09 WSL2 24-thread run
  and the 2026-12 Linux 2-vCPU run use different CPUs and core counts; compare
  ratios within one artifact only.

The local Linux/WSL gate ([`../../scripts/check.sh`](../../scripts/check.sh) step `3b` when `libgmp-dev` headers are installed, or `make bench` / `go test -tags gmp`) runs the GMP build, verification, and benchmark suite locally *(the former `.github/workflows/ci.yml` `cpu-gmp` job was removed in `e4603dc`)*. The archived files are local/devbox runs.

## Implementation Details

- **Algorithm**: Takahashi 2-squaring Fast Doubling (`(*gmpTakahashiState).takahashiStep` for interior bits, 1-multiply `takahashiFinalStep` on `i == 0`), preceded by pure `uint64` prefix `advanceUint64Prefix` (`PERF-11`, `ADR-0016`)
- **Arithmetic**: Uses `github.com/ncw/gmp` bindings to call `libgmp` (`go.mod`: `github.com/ncw/gmp v1.0.5`)
- **Memory Management**: five `gmp.Int` registers (`a`, `c`, `t1`, `t2`, `t3` tracked in `bufs [5]*gmp.Int`) allocated per `CalculateCore` call, rotated by pointer swap (zero `.Set()` copies), and explicitly released via `defer st.clearAll()` before return; no `sync.Pool`, no arena
- **Concurrency**: parallelizes the two disjoint interior squarings `a²` and `c²` via `executeParallel2` when `runtime.GOMAXPROCS(0) > 1 && opts.ParallelThreshold > 0` and estimated operand bit length exceeds `opts.ParallelThreshold`; `FFTThreshold` and `StrassenThreshold` are ignored (`skipFFTCacheConfig() == true`), libgmp selecting its own multiplication algorithm. For what those thresholds gate on the other paths, see [FFT.md § FFT Routing](FFT.md#fft-routing)
- **Result conversion**: `toStdBigIntAndClear` clears every dead `gmp.Int` before calling `res.Bytes()`, clears `res` before `big.Int.SetBytes`, minimizing peak C+Go RSS (see [Direct CGO vs ncw/gmp Evaluation](#direct-cgo-vs-ncwgmp-evaluation-perf-11) above)
- **File**: `internal/fibonacci/calculator_gmp.go`
- **Name()**: Returns `"GMP (Fast Doubling)"`
- **Registration**: `"gmp"` key in every factory `NewDefaultFactory()` builds under `-tags gmp` — `init()` appends `RegisterGMPCalculator` to `taggedRegistrations` (`registry.go`), so `fibcalc -algo gmp` works; see [Auto-Registration](#auto-registration).

## Research backends beyond GMP

FibCalc may cite **FLINT**, other LGPL/GPL C libraries, or experimental arbitrary-precision stacks as *research comparisons*. The current design constraints:

- **No additional mandatory C/C++ backend:** only `math/big` and optional GMP are integrated. Adding another requires a reproducible build matrix, license review, and golden-style equivalence tests on a bounded set of indices — see **ADR-010** in [ARCH.md](../ARCH.md).
- **Extension point:** new calculators register through `Register` on a factory built with `fibonacci.NewDefaultFactory()` (same pattern as `RegisterGMPCalculator` under the `gmp` build tag). Prototypes should live on a dedicated branch or fork until quality and legal criteria are met.
- **Equivalence:** when evaluating a candidate backend, compare against `"fast"` / `"gmp"` on shared `N` values and existing `testdata` where applicable.

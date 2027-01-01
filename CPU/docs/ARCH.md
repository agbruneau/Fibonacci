# FibCalc (`CPU/`) Architecture

> **This document narrates; [`docs/architecture/`](architecture/README.md) draws** — except
> the CLI execution flow, which is drawn inline at the head of
> [§6](#6-data-flow-cli-input-to-final-result). The figures in `docs/architecture/` are
> the authoritative view of the system's shape (**9 packages** — 7 production packages,
> 2 test packages — and **7 direct internal imports** enforced bijectively by
> [`internal/arch_test.go`](../internal/arch_test.go)).

## 0) Figure map

The corpus contains **10 Mermaid figures**: 9 under [`docs/architecture/`](architecture/README.md)
and 1 inline in [§6](#6-data-flow-cli-input-to-final-result).

| Figure (Mermaid block) | What it draws | Explained in |
|---|---|---|
| [`system-context.md`](architecture/system-context.md) | C4-1: the user, optional black-box CLI orchestrators (`Cockpit/` / `Colab/`), and OS / filesystem boundaries | [§1](#1-project-overview) |
| [`container-diagram.md`](architecture/container-diagram.md) | C4-2: the 7 production containers (`Rel` = real Go imports) | [§2](#2-high-level-architecture-clean-architecture) |
| [`dependency-graph.md`](architecture/dependency-graph.md) | The module's **7 direct internal imports** across **9 packages** | [§2](#2-high-level-architecture-clean-architecture), [§3](#3-directory-structure) |
| [`component-diagram.md`](architecture/component-diagram.md) | `classDiagram`: `arith.Engine`, `fib.Runner`, `fibc`, `cert`, `cli` | [§4](#4-core-packages-and-key-types) |
| [`patterns/interface-hierarchy.md`](architecture/patterns/interface-hierarchy.md) | Key structs, callbacks, and error/storage boundaries | [§5](#5-design-patterns) |
| Inline in [§6](#6-data-flow-cli-input-to-final-result) | `cmd/fibcalc` → `cli.Main` / `cli.Run` → POSIX exit code (`0/1/2/3/4/130`) | [§6](#6-data-flow-cli-input-to-final-result) |
| [`flows/config-flow.md`](architecture/flows/config-flow.md) | Precedence: CLI flags → `FIBCALC_*` env → adaptive thresholds → `fib.Options` | [§8](#8-configuration-and-environment) |
| [`flows/fastdoubling.md`](architecture/flows/fastdoubling.md) | `Runner` Takahashi 2-squaring loop, `uint64` prefix, Fermat/NTT dispatch | [§7A](#7a-fast-doubling-runner) |
| [`flows/matrix.md`](architecture/flows/matrix.md) | `signedNat` Q-matrix binary exponentiation, `FibSym`, Strassen-Winograd | [§7B](#7b-matrix-exponentiation-runner) |
| [`flows/fft-pipeline.md`](architecture/flows/fft-pipeline.md) | `arith.Engine`: Tier 1 Karatsuba → Tier 2 Fermat FFT → Tier 3 3-prime NTT | [§7C](#7c-three-tier-arithmetic-engine-internalarith) |

Supporting reference documents:

| Document | Role |
|---|---|
| [`patterns/design-patterns.md`](architecture/patterns/design-patterns.md) | Authoritative inventory of architectural patterns and implementation sites |
| [`validation/validation-report.md`](architecture/validation/validation-report.md) | Reproducible verification of the 9-package / 7-edge DAG and class/interface contracts |

## 1) Project Overview

**FibCalc** (`github.com/agbruneau/Fib/CPU`) is a high-performance Fibonacci $F(N)$,
Lucas $L(N)$, and simultaneous pair $(F(N), L(N))$ calculator written in pure Go and
Plan 9 assembly around a single little-endian **`[]uint64`** limb representation
(`limbBits = 64` constant on all architectures, including 32-bit targets;
[ADR-0019](adr/0019-native-uint64-stateless-rewrite.md)).

- **Go version:** `1.26.1`+ ([`go.mod`](../go.mod) declares `go 1.26.1`, zero `toolchain` directive).
- **Direct dependencies (3 total, 0 indirect):** `golang.org/x/sync v0.22.0`, `golang.org/x/sys v0.47.0`, and test-only `pgregory.net/rapid v1.3.0` (no `charmbracelet/*`, no `gopsutil`, no `gmp`).
- **Codebase stats:** run `make stats` for canonical package and LOC counts.
- **Safety & hygiene invariants ([`internal/invariants_test.go`](../internal/invariants_test.go)):** `0 unsafe`, `0 //go:linkname`, `0 //nolint`, `0 #nosec` (production and tests), `0 runtime.ReadMemStats` in production (`runtime/metrics` exclusively), `0` business `func init()`, `0` global `sync.*`/`atomic.*`/`chan` state outside the 2-site allowlist (`gcGlobalMu` in `internal/fib` guarding its 5 GC bookkeeping variables, and `getBinetConstants` `sync.OnceValue` in `internal/cert`), `0 math/big` in `internal/{arith,fib,cli}` and `cmd/fibcalc`, and `0` AVX-512 `zmm` instructions across module symbols.

> **Figure — [`architecture/system-context.md`](architecture/system-context.md).** FibCalc interacts with the user (or optionally with black-box monorepo CLI orchestrators such as `Cockpit/` and `Colab/` via `-machine` and `-progress-stderr`), the OS (signals, CPU topology via `GOMAXPROCS`, `runtime/metrics`, OS RAM/disk probes, precise clock), and the local filesystem (atomic binary `"FIBC"`/`"LUCC"` v1 outputs, `TitanCert` JSON attestations, Ed25519 keys, and optional `pprof` profiles).

## 2) High-Level Architecture (Clean Architecture)

FibCalc is structured as a strict **9-package** DAG (`7` production packages + `2` test packages) with **7 direct internal imports**:

| Package | Layer / Role | Direct Internal Imports |
|---|---|---|
| `cmd/fibcalc` | CLI binary entrypoint (`Version`, `Commit`, `BuildDate` via `-ldflags`) | `internal/cli` |
| `cmd/generate-golden` | Independent iterative `math/big` oracle for the 26 golden vectors | *(none — standalone)* |
| `internal/arith` | Pure leaf: `Nat` (`[]uint64`), `*Engine`, 61 ASM + pure-Go kernels, Karatsuba, Fermat FFT, 3-prime NTT | *(none — pure leaf)* |
| `internal/fibc` | Pure leaf: `"FIBC"` v1 / `"LUCC"` v1 codecs, `BoundarySHA256`, Merkle RFC 6962, `ReduceModPrimes`, $O(1)$ `sci` | *(none — pure leaf)* |
| `internal/cert` | Oracle witnesses, Binet 832-bit bounds, `TitanCert v1/v1.1/v1.2`, Ed25519, `Build` / `VerifyFile` / `Compare` | `internal/fibc` |
| `internal/fib` | `*Runner`, Takahashi `fast`, `matrix`, `StreamRange` / `StreamIndices`, `~2.66×` `Arena`, piecewise memory budget, monotone `GCController` | `internal/arith` |
| `internal/cli` | 37 flags, 21 `FIBCALC_*` env vars, OS preflight (`0 unsafe`), `writeAtomicFile`, display, `Main` / `Run` | `internal/arith`, `internal/cert`, `internal/fib`, `internal/fibc` |
| `internal` | Test package: bijective DAG gate (`arch_test.go`) and repository invariants (`invariants_test.go`) | *(none)* |
| `test/e2e` | Test package: compiled-binary E2E and `FIBCALC_REF_BIN` differential test suites | *(none)* |

> **Figures — [`architecture/dependency-graph.md`](architecture/dependency-graph.md) and [`architecture/container-diagram.md`](architecture/container-diagram.md).**

## 3) Directory Structure

```text
CPU/
├── cmd/
│   ├── fibcalc/           # CLI entrypoint (main.go) + committed default.pgo (253,372 B)
│   └── generate-golden/   # Independent iterative math/big golden vector generator
├── internal/
│   ├── arch_test.go       # Bijective 9-package / 7-edge DAG gate + 4 negative checks
│   ├── invariants_test.go # 11 TestRepoInvariants + TestMarkdownLinksValid + 12 negative witnesses
│   ├── arith/             # Nat ([]uint64), Engine, 31 amd64 / 30 arm64 ASM + pure-Go kernels, Karatsuba, Fermat FFT, 3-prime NTT
│   ├── fibc/              # FIBC v1 / LUCC v1 codecs, Boundary, Merkle RFC 6962, ReduceModPrimes, O(1) sci61/scientific
│   ├── cert/              # Oracle witnesses, Binet 832b, TitanCert v1/v1.1/v1.2, Ed25519, Build/Verify/Compare
│   ├── fib/               # Runner, Takahashi fast, matrix, StreamRange/Indices, Arena, budget, GCController
│   └── cli/               # 37 flags, 21 FIBCALC_* env vars, preflight_*, clock_*, atomicfile, display, Main/Run
├── scripts/               # tools.env (pinned linters/scanners), check.ps1 (Windows), check.sh (POSIX)
└── test/e2e/              # Compiled-binary E2E (e2e_test.go) and cross-binary differential (diff_test.go) suites
```

## 4) Core Packages and Key Types

### Package APIs

- **`internal/arith`**: `Nat` (`[]uint64`), `*Engine`, `EngineConfig`, `MulOpts`, `FermatPlan`, `PolValues`, `LocalFFTCache`, `Bump`, sentinels (`ErrEngineClosed`, `ErrInvalidFFTParams`, `ErrShapeMismatch`, `ErrNTTLimitExceeded`). Zero `math/big`, zero global state.
- **`internal/fibc`**: `"FIBC"` v1 (`Magic`, `Version`, `HeaderSize`, `MaxBitlen`, `Header`, `ReadFrame`, `ReadLimbs`, `WriteLimbs`, `StreamWriter`), `"LUCC"` v1 (`LucasMagic`, `ReadLucasFrame`, `ReadLucasLimbs`, `WriteLucasLimbs`, `InspectSingleFrame`, `InspectMixedFrameStreamWithMerkle`), `BoundarySHA256`, `LucasBoundarySHA256`, `MerkleBuilder`, `MerkleProof`, `ComputeFileMerkleRoot`, `ReduceModPrimes`, `FormatScientific61`, `FormatScientific`, `AppendScientific`.
- **`internal/cert`**: `ExactBitlen`, `ExactBitlenLucas`, `IsPrime64`, `DrawChallengePrimes`, `FastDoublingModUint64`, `FastDoublingMod2Pow64W`, `CheckCassiniModM1`, `CheckPellIdentityMod`, `VerifyTopLimbsBinet`, `VerifyLucasTopLimbsBinet`, `TitanCertificate`, `Build`, `Verify`, `VerifyFile`, `LoadAndVerifyFile`, `Compare`, `CompareResult`, `CompareReport`, `SignEd25519`, `VerifyEd25519`, `LoadEd25519PrivateKeyFile`, `LoadEd25519PublicKeyFile`.
- **`internal/fib`**: `*Runner`, `Algorithm`, `Sequence`, `GCMode`, `Options`, `Result`, `ProgressFunc`, `EmitFunc`, `MemoryEstimate`, `EstimateMemory`, `CanCalculate`, `IsAddressable`, `ParseMemoryLimit`, `Arena`, `ArenaSizingForN`, `GCController`, `StreamRange`, `StreamIndices`, `MemoryError`, `InvalidOptionError`.
- **`internal/cli`**: Exported API — `BuildInfo`, `AppConfig`, `Main`, `Run`, `ParseConfig`, `ApplyAdaptiveThresholds`, `ListSpec`, `ParseListSpec`, `ParseMerkleChunkSize`, `ErrorCoder`, `ErrorCodeFor`, `ExitCodeFor`, typed errors (`ConfigError`, `CalculationError`, `MemoryLimitParseError`, `IndexTooLargeError`, `DiskSpaceError`), and `StderrProgressReporter`. Internal helpers include `writeAtomicFile` (per-file temp + `0600` + `Sync` + `Rename`), `createScopedFile` (`os.OpenRoot`), `validatePreflight`, `executeSingleAlgos`, and `runAlgosConcurrent`.

### Binary & Cryptographic Schemas (`internal/fibc` & `internal/cert`)

- **Canonical `"FIBC"` v1 & `"LUCC"` v1 frames**: Fixed **24-byte little-endian header** (`magic[4]` = `"FIBC"` or `"LUCC"`, `version uint32 = 1`, `n uint64`, `bitlen uint64 <= 2^61`), followed by $L = \lceil \text{bitlen}/64 \rceil$ normalized little-endian `uint64` limbs (`8*L` bytes, no trailing zero limb). In `"FIBC"` v1, `bitlen == 0` iff `n == 0` (`F(0)` is 24 bytes); in `"LUCC"` v1, `bitlen >= 1` always (`L(0) = 2` is 32 bytes). Streams use `256 KiB` buffered I/O (`StreamWriter`) and domain-separated boundaries (`FIBTITAN-BOUNDARY-V1` / `FIBTITAN-LUCAS-BOUNDARY-V1`, `BoundaryLimbWindow = 8`).
- **Streaming Merkle RFC 6962**: `MerkleBuilder` hashes power-of-two chunks in `[1 MiB, 64 MiB]` (default `16 MiB`) with `FIBTITAN-MERKLE-LEAF-V1` / `FIBTITAN-MERKLE-NODE-V1` separation and right promotion (CVE-2012-2459 immune), in $O(1)$ stack memory (`[64][32]byte`).
- **`TitanCert v1 / v1.1 / v1.2`**: `ProtocolVersion = 4`, 37 JSON fields across versions (`MaxJSONBytes = 4096` B for `v1`/`v1.1`/`v1.2 lucas`, `MaxPairJSONBytes = 6144` B for `v1.2 pair`, `MaxFileBytes = 64 KiB` reader cap), wire-compatible with `GPU/` (`FibTitan`). Verified against exact 128-bit `ExactBitlen`/`ExactBitlenLucas` (up to `MaxSupportedIndex = 2.5e18`), 832-bit Binet bounds (`VerifyTopLimbsBinet`), step primes `M1 = 2^63-25` & `M2 = 2^62-57`, Cassini & Pell identities, `16..32` CSPRNG 63-bit challenge primes outside 42 `ForbiddenPrimes`, and optional deterministic Ed25519 signature (`FIBTITAN-SIG-V1`, `0600` POSIX key check). `VerifyFile` returns `VERIFIED_END_TO_END` for streamed binary frames and `CERT_CONSISTENT_NOT_E2E_PROOF` for standalone `.cert.json` files.

> **Figure — [`architecture/component-diagram.md`](architecture/component-diagram.md).**

## 5) Design Patterns

FibCalc uses instance-owned resources (`*arith.Engine` and `*fib.Runner`), explicit strategy dispatch (`fast` vs `matrix` and Tier 1/2/3 arithmetic), scoped bump and arena allocators, detached final-step allocation, per-file atomic writes, and fail-closed verification. See the authoritative inventory in [`docs/architecture/patterns/design-patterns.md`](architecture/patterns/design-patterns.md) and [`docs/architecture/patterns/interface-hierarchy.md`](architecture/patterns/interface-hierarchy.md).

## 6) Data Flow: CLI Input to Final Result

```mermaid
flowchart TD
  A["cmd/fibcalc/main.go: main()"] --> B["cli.Main / cli.Run"]
  B --> C{"-version / -V or -h / --help?"}
  C -- "yes" --> D["PrintVersion / Usage -> exit 0"]
  C -- "no" --> E["ParseConfig (37 flags + 21 FIBCALC_* + Validate) -> ApplyAdaptiveThresholds"]
  E --> F{"-verify set?"}
  F -- "yes" --> G["runVerify: cert.VerifyFile (1-pass Merkle + witnesses) + optional CompareResult -> exit 0 / 3 / 1"]
  F -- "no" --> H{"-list or -range set?"}
  H -- "yes" --> I["validatePreflight -> NewEngine + NewRunner -> StreamRange / StreamIndices (rolling buffers)"]
  H -- "no" --> J["validatePreflight (RAM/Disk) -> NewEngine + NewRunner -> executeSingleAlgos / runAlgosConcurrent"]
  J --> K{"-cert-out or -compare-cert?"}
  K -- "yes" --> L["finalizeCryptoAndSave: saveSingleResultFile (none/sci) -> cert.Build (streams -format bin in writeAtomicFile) -> -cert-out + optional CompareResult"]
  K -- "no" --> M["presentSingle / saveSingleResultFile (writeAtomicFile) -> POSIX exit 0/1/2/3/4/130"]
```

1. **`cmd/fibcalc/main.go`** forwards `os.Args[1:]` and link-time `Version`, `Commit`, `BuildDate` into `cli.Main`.
2. **`ParseConfig` & `ApplyAdaptiveThresholds`** enforce strict base-10 `-n` (no leading zeros, no positional arguments), reject removed flags (`-tui`, `-calibrate`, `-completion`, etc. as undefined flags) and `-algo fft` (in `AppConfig.Validate`) with `exit 4`, apply `FIBCALC_*` overrides, and resolve `0`-valued parallelism and Strassen thresholds by `runtime.GOMAXPROCS(0)` (with `DefaultFFTThreshold = 220,000` bits uniform across all architectures).
3. **`runVerify`** verifies `.fibc`, `.lucc`, `pair`, or `.cert.json` files without touching the compute engine (`exit 0` pass, `exit 3` verification/compare mismatch, `exit 1` stdout write failure).
4. **`runList`** streams sequences over pre-allocated rolling `[]uint64` buffers (`StreamRange` achieves zero per-term allocations; `StreamIndices` reuses duplicates and nearby additive transitions within delta `<= 64`).
5. **`runSingle`** creates a single shared `*arith.Engine` and `*fib.Runner`, runs `fast` and/or `matrix` (`executeSingleAlgos` / `runAlgosConcurrent` via `errgroup`) under `signal.NotifyContext` (`SIGINT`/`SIGTERM`), timeout, and `GCController`, checks exact equality across `fast` and `matrix` on `-algo all` (`exit 3` on mismatch), and commits outputs via `writeAtomicFile` (`0600` temp + `Sync` + `Rename`). When `-format bin` is paired with `-cert-out` / `-compare-cert`, `cert.Build` verifies all witnesses fail-closed before streaming a single byte into `-o`, and `-cert-out` is written atomically only after `cert.Build` succeeds; non-binary `-o` (`none`/`sci`) is saved via `saveSingleResultFile` prior to `cert.Build`.

### POSIX Exit Codes & Machine Error Codes (`internal/cli/errors.go`)

| POSIX Exit | Constant | Canonical `-machine` `ERR_*` Code(s) | Trigger |
|---:|---|---|---|
| `0` | `ExitSuccess` | `OK` | Calculation, list, verification, or comparison succeeded |
| `1` | `ExitErrorGeneric` | `ERR_RUNTIME_IO` | Generic runtime or filesystem I/O error |
| `2` | `ExitErrorTimeout` | `ERR_TIMEOUT` | Calculation exceeded `-timeout` (`context.DeadlineExceeded`) |
| `3` | `ExitErrorMismatch` | `ERR_VERIFY_FAILED` | `-algo all` mismatch, `-verify` failure, `cert.Build` witness failure, or `-compare-cert` mismatch |
| `4` | `ExitErrorConfig` | `ERR_USAGE`, `ERR_PREFLIGHT_RAM`, `ERR_PREFLIGHT_DISK` | Invalid flag/env/positional arg, unaddressable $N$, RAM budget or disk space preflight failure |
| `130` | `ExitErrorCanceled` | `ERR_CANCELED` | Interrupted by `SIGINT` / `SIGTERM` (`context.Canceled`) |

## 7) Algorithm Pipelines

### 7A) Fast Doubling (`Runner`)

`internal/fib/fast.go` executes the pure `uint64` prefix (`<= 93` for `fib`, `<= 92` for `lucas`/`pair`) via `advanceUint64Prefix` before acquiring state, then runs Takahashi's 2-squaring recurrence (`a = F(k), c = F(k-1)`) inside an interior `~2.66×` `Arena` (5 equal slots carved with 3-index non-aliasing slicing for `n > 1000`). On the final bit (`i == 0`):
- Single-sequence `fib` / `lucas` passes `dst = nil` to `Mul` / `Sqr` / `MulNTTFinal` / `SqrNTT` (1 product, or 1 squaring for even `lucas`), allocating the detached result outside the arena.
- Dual-sequence `pair` (`executeFastPairFinal`) pre-allocates detached `sa, sc` outside the arena and fuses both results via `takahashiCombinePairFinal`.
- Before giant Tier 3 NTT final products (`>= 192 << 20` limbs), `releaseArenaBeforeGiantFinal` discards the arena and bump allocator, purges large word pools, runs `runtime.GC(); debug.FreeOSMemory()`, and passes `FreeX`/`FreeY` callbacks to `MulNTTFinal`/`SqrNTT`.

See [`flows/fastdoubling.md`](architecture/flows/fastdoubling.md) and [`algorithms/FAST_DOUBLING.md`](algorithms/FAST_DOUBLING.md).

### 7B) Matrix Exponentiation (`Runner`)

`internal/fib/matrix.go` computes $Q^{n-1}$ using `signedNat`, `FibSym` symmetric multiplication (3 products), 2-squaring `Q^(2^i)` (`knownFibDet`), Strassen-Winograd fallback (`> StrassenThreshold`, skipping $P_1$ when $S_2 = 0$ or $S_6 = 0$), and stack-bounded `LocalFFTCache` (`[14]` inline slots + dynamic overflow) for **matrix multiplications** (`executeMatrixFFTProducts`; matrix squarings do not use `LocalFFTCache`). On the final bit, `SequenceFib` uses `multiplyFinalMatrixEntry` (2 products for `res.a` only), while `SequenceLucas` / `SequencePair` compute the full step and derive $L(n)$ via `buildFinalEvenOperand`. See [`flows/matrix.md`](architecture/flows/matrix.md) and [`algorithms/MATRIX.md`](algorithms/MATRIX.md).

### 7C) Three-Tier Arithmetic Engine (`internal/arith`)

`Engine.Mul` and `Engine.Sqr` route operands across three tiers with zero global state:
1. **Tier 1 (`karatsuba.go`)**: Multiplication uses `basicMul` for `ny < 40` limbs (`karatsubaThreshold = 40`) and symmetric Karatsuba (`karatsubaTile` / `karatsubaMul`) for `ny >= 40` limbs; squaring uses `basicMul` for `n < 12` limbs (`basicSqrThreshold = 12`), `basicSqr` for `12 <= n <= 80` limbs (`karatsubaSqrThreshold = 80`), and `karatsubaSqr` for `n > 80` limbs.
2. **Tier 2 (`fermat.go`, `fft*.go`)**: Engaged when `BitLen > DefaultFFTThresholdBits` (`220,000` bits uniformly on 32-bit and 64-bit targets) and combined limbs `< DefaultNTTThresholdLimbs` (`192 << 20` = `201,326,592` limbs = `1,536 MiB`). Executes recursive Schönhage–Strassen Fermat FFT with bump-hosted negacyclic recursion above `DefaultFermatRecLimbs = 704` limbs ($O(n \log n \log \log n)$).
3. **Tier 3 (`ntt_*.go`)**: Engaged when combined limbs `>= 192 << 20` limbs (`1,536 MiB`). Executes 3-prime 64-bit `5-smooth` 4-step Bailey NTT ($P_1 = 2^{64}-2^{32}+1$, $P_2 = 2^{64}-2^{40}+1$, $P_3 = 2^{64}-241\cdot 2^{32}+1$) with 192-bit Garner CRT and a bounded `64 MiB` / `18`-entry plan LRU cache. Operates in **Direct** mode by default (or `-memory-limit >= 48G`) and switches `MulNTTFinal` automatically to **Compact** 1-level Karatsuba `N/2` mode when `0 < MemoryLimitBytes < 48 GiB` (`SqrNTT` always runs Direct).

See [`flows/fft-pipeline.md`](architecture/flows/fft-pipeline.md), [`algorithms/BIGFFT.md`](algorithms/BIGFFT.md), and [`algorithms/FFT.md`](algorithms/FFT.md#fft-routing).

### Memory Budget & Monotone GC Control (`internal/fib`)

- **Two-regime `EstimateMemory`** (`internal/fib/budget.go`): Transitions at `NTTBudgetKneeBytes = 1536 << 20` (`1,536 MiB`, aligned with `DefaultNTTThresholdLimbs * 8`), yielding `15.81 GiB` at `10B`, `28.26 GiB` at `50B`, and `37.51 GiB` at `100B` (keeping Compact mode reachable below `CompactNTTMemoryThreshold = 48 GiB`). `IsAddressable` rejects unaddressable targets exceeding `AddressableHeapBytes` (`256 TiB` on 64-bit, `4 GiB` on 32-bit).
- **Monotone `GCController`** (`internal/fib/gc_control.go`): Panic-safe `WithGC` disables GC (`GOGC = -1`) in `auto` (`n >= 1,000,000`) and `aggressive` modes while installing a monotone saturating `GOMEMLIMIT` floor `max(3*Sys, 2*EstimateMemory(n))` (read via `runtime/metrics` `/memory/classes/total:bytes`, never overwriting an explicit user `GOMEMLIMIT`). Synchronous `runtime.GC()` on exit runs only in `aggressive` mode.

## 8) Configuration and Environment

Precedence is strictly **CLI flags (`37` registered flags) > `FIBCALC_*` environment variables (`21` vars, plus `NO_COLOR`) > adaptive hardware defaults**. Defaults: `-n 100000000`, `-algo all`, `-sequence fib`, `-format none`, `-precision 7`, `-timeout 5m`, `-gc-control auto`, `-log-level off`, `-challenge-primes 16`, `-merkle-chunk 16M` (when certifying/verifying with Merkle). See [`flows/config-flow.md`](architecture/flows/config-flow.md) and [`.env.example`](../.env.example).

## 9) Testing & Quality Gates

Every change is verified by [`internal/arch_test.go`](../internal/arch_test.go) (`1` nominal + `4` negative DAG violation checks), [`internal/invariants_test.go`](../internal/invariants_test.go) (`11` `TestRepoInvariants` subtests + top-level `TestMarkdownLinksValid` + `12` negative witnesses in `TestInvariantCheckersRejectViolations`), [`scripts/check.ps1`](../scripts/check.ps1), [`scripts/check.sh`](../scripts/check.sh), [`test/e2e/`](../test/e2e/e2e_test.go), and the monorepo formal verification suite (`formal/`). See [`TESTING.md`](TESTING.md).

> **DAS 2027 (référence monorepo)** : voir `Docs/das/13-moteurs-calcul-fibonacci.md` pour la synthèse comparée et la vulgarisation `CPU/` vs `GPU/`.

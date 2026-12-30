# FibCalc (`CPU/`) Architecture

> **This document narrates; [`docs/architecture/`](architecture/README.md) draws** — except
> the CLI execution flow, which is drawn inline at the head of
> [§6](#6-data-flow-cli-input-to-final-result). The figures in `docs/architecture/` are
> the authoritative view of the system's shape (7 production packages, 2 test packages,
> **7 internal import edges** enforced by [`internal/arch_test.go`](../internal/arch_test.go)).

## 0) Figure map

The corpus contains **10 Mermaid figures**: 9 under [`docs/architecture/`](architecture/README.md)
and 1 inline in [§6](#6-data-flow-cli-input-to-final-result).

| Figure (Mermaid block) | What it draws | Explained in |
|---|---|---|
| [`system-context.md`](architecture/system-context.md) | C4-1: the user and external OS / filesystem boundaries | [§1](#1-project-overview) |
| [`container-diagram.md`](architecture/container-diagram.md) | C4-2: the 7 production containers (`Rel` = real Go imports) | [§2](#2-high-level-architecture-clean-architecture) |
| [`dependency-graph.md`](architecture/dependency-graph.md) | The module's **7 direct internal imports** across 9 packages | [§2](#2-high-level-architecture-clean-architecture), [§3](#3-directory-structure) |
| [`component-diagram.md`](architecture/component-diagram.md) | `classDiagram`: `arith.Engine`, `fib.Runner`, `fibc`, `cert`, `cli` | [§4](#4-core-packages-and-key-types) |
| [`patterns/interface-hierarchy.md`](architecture/patterns/interface-hierarchy.md) | Key structs, callbacks, and error/storage boundaries | [§5](#5-design-patterns) |
| Inline in [§6](#6-data-flow-cli-input-to-final-result) | `cmd/fibcalc` → `cli.Main` / `cli.Run` → POSIX exit code | [§6](#6-data-flow-cli-input-to-final-result) |
| [`flows/config-flow.md`](architecture/flows/config-flow.md) | Precedence: CLI flags → `FIBCALC_*` env → adaptive thresholds → `fib.Options` | [§8](#8-configuration-and-environment) |
| [`flows/fastdoubling.md`](architecture/flows/fastdoubling.md) | `Runner` Takahashi 2-squaring loop, `uint64` prefix, Fermat/NTT dispatch | [§7A](#7a-fast-doubling-runner) |
| [`flows/matrix.md`](architecture/flows/matrix.md) | `signedNat` Q-matrix binary exponentiation, `FibSym`, Strassen-Winograd | [§7B](#7b-matrix-exponentiation-runner) |
| [`flows/fft-pipeline.md`](architecture/flows/fft-pipeline.md) | `arith.Engine`: Tier 1 Karatsuba → Tier 2 Fermat FFT → Tier 3 3-prime NTT | [§7C](#7c-three-tier-arithmetic-engine-internalarith) |

Supporting reference documents:

| Document | Role |
|---|---|
| [`patterns/design-patterns.md`](architecture/patterns/design-patterns.md) | Authoritative inventory of architectural patterns and implementation sites |
| [`validation/validation-report.md`](architecture/validation/validation-report.md) | Reproducible verification of the 7-edge DAG and class/interface contracts |

## 1) Project Overview

**FibCalc** (`github.com/agbruneau/Fib/CPU`) is a high-performance Fibonacci $F(N)$ and
Lucas $L(N)$ calculator written in pure Go and Plan 9 assembly around a single
little-endian **`[]uint64`** limb representation (`limbBits = 64` constant on all
architectures).

- **Go version:** `1.26.1`+ (`go.mod` declares `go 1.26.1`, no `toolchain` directive).
- **Direct dependencies:** `golang.org/x/sync`, `golang.org/x/sys`, and test-only `pgregory.net/rapid` (no `charmbracelet/*`, no `gopsutil`, no `gmp`).
- **Codebase stats:** run `make stats` for canonical package and LOC counts.
- **Safety & hygiene invariants (`internal/invariants_test.go`):** `0 unsafe`, `0 //go:linkname`, `0 //nolint`, `0 #nosec` (production and tests), `0 runtime.ReadMemStats` (`runtime/metrics` only), `0` business `func init()`, `0` global mutable/concurrent state outside the 2-site allowlist (`gcGlobalMu` in `internal/fib` and `getBinetConstants` in `internal/cert`), and `0` AVX-512 `zmm` instructions in module symbols.

> **Figure — [`architecture/system-context.md`](architecture/system-context.md).** FibCalc interacts only with the user, the OS (signals, CPU topology, `runtime/metrics` / memory probes), and the local filesystem (atomic binary `"FIBC"`/`"LUCC"` outputs, `TitanCert` JSON attestations, Ed25519 keys, and optional `pprof` profiles).

## 2) High-Level Architecture (Clean Architecture)

FibCalc is structured as a strict 7-production-package DAG with **7 internal import edges**:

- **Entry & CLI (`cmd/fibcalc` → `internal/cli`)**: binary entrypoint and CLI orchestration, configuration, OS preflight, atomic file writes, and display.
- **Calculation Engine (`internal/fib` → `internal/arith`)**: `*fib.Runner` executing Takahashi Fast Doubling (`fast`), symmetric Q-matrix exponentiation (`matrix`), streaming ranges/indices (`StreamRange`, `StreamIndices`), interior arena (`~2.66×`), piecewise memory budget, and monotone `GCController`.
- **Cryptographic Attestation (`internal/cert` → `internal/fibc`)**: modular witnesses, 832-bit Binet bounds, `TitanCert v1/v1.1/v1.2`, Ed25519 signing/verification (`os.OpenRoot`), fail-closed `Build`, single-pass `VerifyFile`, and `Compare`.
- **Pure Leaves (`internal/arith`, `internal/fibc`, `cmd/generate-golden`)**: zero internal imports.
- **Test Packages (`internal`, `test/e2e`)**: autonomous architecture/invariant gates and E2E/differential tests.

> **Figures — [`architecture/dependency-graph.md`](architecture/dependency-graph.md) and [`architecture/container-diagram.md`](architecture/container-diagram.md).**

## 3) Directory Structure

```text
CPU/
├── cmd/
│   ├── fibcalc/           # CLI entrypoint + default.pgo
│   └── generate-golden/   # Independent iterative math/big golden generator
├── internal/
│   ├── arch_test.go       # Bijective 9-package / 7-edge DAG gate
│   ├── invariants_test.go # 11 autonomous invariants + negative witnesses + Markdown link check
│   ├── arith/             # Nat ([]uint64), Engine, 31 amd64 / 30 arm64 ASM + pure-Go kernels, Karatsuba, Fermat FFT, 3-prime NTT
│   ├── fibc/              # FIBC v1 / LUCC v1 codecs, Boundary, Merkle RFC 6962, ReduceModPrimes, O(1) sci
│   ├── cert/              # Oracle witnesses, Binet 832b, TitanCert v1/v1.1/v1.2, Ed25519, Build/Verify/Compare
│   ├── fib/               # Runner, Takahashi fast, matrix, StreamRange/Indices, arena, budget, GCController
│   └── cli/               # 37 flags, 21 FIBCALC_* env vars, preflight, atomicfile, display, Main/Run
├── scripts/               # tools.env, check.ps1, check.sh
└── test/e2e/              # Binary E2E and CPU differential test suites
```

## 4) Core Packages and Key Types

- **`internal/arith`**: `Nat` (`[]uint64`), `*Engine`, `EngineConfig`, `MulOpts`, `FermatPlan`, `LocalFFTCache`, `Bump`, sentinels (`ErrEngineClosed`, `ErrInvalidFFTParams`, `ErrShapeMismatch`, `ErrNTTLimitExceeded`). Zero `math/big`, zero global state.
- **`internal/fibc`**: `"FIBC"` v1 (`Magic`, `Header`, `ReadFrame`, `WriteLimbs`, `StreamWriter`), `"LUCC"` v1 (`LucasMagic`, `ReadLucasFrame`, `WriteLucasLimbs`), `BoundarySHA256`, `LucasBoundarySHA256`, `MerkleBuilder`, `ComputeFileMerkleRoot`, `ReduceModPrimes`, `FormatScientific61`, `FormatScientific`, `AppendScientific`.
- **`internal/cert`**: `ExactBitlen`, `ExactBitlenLucas`, `IsPrime64`, `DrawChallengePrimes`, `TitanCertificate`, `Build`, `Verify`, `VerifyFile`, `Compare`, `LoadEd25519PrivateKeyFile`, `LoadEd25519PublicKeyFile`.
- **`internal/fib`**: `*Runner`, `Options`, `Result`, `EstimateMemory`, `ArenaSizingForN`, `GCController`, `StreamRange`, `StreamIndices`.
- **`internal/cli`**: `BuildInfo`, `AppConfig`, `Main`, `Run`, `ParseConfig`, `ApplyAdaptiveThresholds`, `writeAtomicFile`.

> **Figure — [`architecture/component-diagram.md`](architecture/component-diagram.md).**

## 5) Design Patterns

FibCalc uses instance-owned resources (`*arith.Engine` and `*fib.Runner`), explicit strategy dispatch (`fast` vs `matrix` and Tier 1/2/3 arithmetic), scoped bump and arena allocators, zero-copy final handoff, and fail-closed verification. See the authoritative inventory in [`docs/architecture/patterns/design-patterns.md`](architecture/patterns/design-patterns.md) and [`docs/architecture/patterns/interface-hierarchy.md`](architecture/patterns/interface-hierarchy.md).

## 6) Data Flow: CLI Input to Final Result

```mermaid
flowchart TD
  A["cmd/fibcalc/main.go: main()"] --> B["cli.Main / cli.Run"]
  B --> C{"--version or --help?"}
  C -- yes --> D["PrintVersion / Usage -> exit 0"]
  C -- no --> E["ParseConfig (37 flags + 21 FIBCALC_*)<br/>ApplyAdaptiveThresholds"]
  E --> F{"--verify?"}
  F -- yes --> G["cert.VerifyFile (single-pass Merkle + witnesses)<br/>+ optional Compare -> exit 0 / 3"]
  F -- no --> H{"--list or --range?"}
  H -- yes --> I["Preflight -> Engine + Runner.StreamRange/Indices<br/>rolling buffers (0 alloc/term in Range)"]
  H -- no --> J["Preflight RAM/Disk -> NewEngine + NewRunner<br/>executeAlgos (fast | matrix | all via errgroup)"]
  J --> K{"-cert-out / -compare-cert?"}
  K -- yes --> L["cert.Build (fail-closed witnesses)<br/>1-pass writeAtomicFile (-o and -cert-out)"]
  K -- no --> M["presentSingle / writeAtomicFile -> POSIX exit 0/1/2/3/4/130"]
```

1. **`cmd/fibcalc/main.go`** forwards `os.Args[1:]` and link-time `Version`, `Commit`, `BuildDate` into `cli.Main`.
2. **`ParseConfig` & `ApplyAdaptiveThresholds`** enforce strict decimal `-n`, reject removed flags (`-tui`, `-calibrate`, `-completion`, `-algo fft`, etc.) with `exit 4`, apply `FIBCALC_*` overrides, and resolve `0` thresholds by CPU core count and word width.
3. **`runVerify`** verifies `.fibc`, `.lucc`, `pair`, or `.cert.json` files without touching the compute engine.
4. **`runList`** streams sequences over rolling `[]uint64` buffers (`StreamRange` / `StreamIndices`).
5. **`runSingle`** creates a single shared `*arith.Engine` and `*fib.Runner`, runs `fast` and/or `matrix` under `signal.NotifyContext` + timeout + `GCController`, checks consistency on `-algo all`, and commits `-o` / `-cert-out` atomically via `writeAtomicFile` only after all witnesses pass.

## 7) Algorithm Pipelines

### 7A) Fast Doubling (`Runner`)

`internal/fib/fast.go` executes the `uint64` prefix (`<= 93` fib, `<= 92` lucas/pair) and then Takahashi's 2-squaring recurrence (`a = F(k), c = F(k-1)`) inside an interior `~2.66×` arena, switching to a pre-allocated detached final slice (`sa, sc` outside the arena) on `i == 0` and releasing the arena before giant NTT final products. See [`flows/fastdoubling.md`](architecture/flows/fastdoubling.md) and [`algorithms/FAST_DOUBLING.md`](algorithms/FAST_DOUBLING.md).

### 7B) Matrix Exponentiation (`Runner`)

`internal/fib/matrix.go` computes $Q^{n-1}$ using `signedNat`, `FibSym` (3 products), 2-squaring `Q^(2^i)`, Strassen-Winograd fallback (`> 1,024` bits), and stack-bounded `LocalFFTCache` (`[14]`). See [`flows/matrix.md`](architecture/flows/matrix.md) and [`algorithms/MATRIX.md`](algorithms/MATRIX.md).

### 7C) Three-Tier Arithmetic Engine (`internal/arith`)

`Engine.Mul` and `Engine.Sqr` route operands across Schoolbook/Karatsuba (`<= 220,000` bits), recursive Fermat FFT (`<= 192M` limbs, negacyclic recursion above `704` limbs), and 3-prime 64-bit 5-smooth 4-step NTT (`> 192M` limbs, Direct or Compact). See [`flows/fft-pipeline.md`](architecture/flows/fft-pipeline.md) and [`algorithms/BIGFFT.md`](algorithms/BIGFFT.md).

## 8) Configuration and Environment

Precedence is strictly **CLI flags > `FIBCALC_*` environment variables (21 vars) > adaptive hardware defaults**. See [`flows/config-flow.md`](architecture/flows/config-flow.md) and [`.env.example`](../.env.example).

## 9) Testing & Quality Gates

Every change is verified by `internal/arch_test.go`, `internal/invariants_test.go` (11 invariants + 11 negative witnesses + `TestMarkdownLinksValid`), `scripts/check.ps1`, `scripts/check.sh`, and `test/e2e`. See [`TESTING.md`](TESTING.md).

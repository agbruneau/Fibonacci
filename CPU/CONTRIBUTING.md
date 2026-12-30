# Contributing to Fibonacci Calculator (`FibCalc`)

Thank you for your interest in contributing to FibCalc! This document provides guidelines and invariants for contributors.

## Table of Contents

- [Code of Conduct](#code-of-conduct)
- [Getting Started](#getting-started)
- [Development Setup](#development-setup)
- [Making Changes](#making-changes)
- [Pull Request Process](#pull-request-process)
- [Coding Standards](#coding-standards)
- [Testing Guidelines](#testing-guidelines)
- [Documentation](#documentation)
- [Reporting Issues](#reporting-issues)

## Code of Conduct

Be respectful and inclusive, accept constructive criticism gracefully, and focus on verifiable technical evidence.

## Getting Started

1. **Fork the repository** on GitHub.
2. **Clone your fork** locally:
   ```bash
   git clone https://github.com/YOUR-USERNAME/Fibonacci.git
   cd Fibonacci/CPU
   ```
3. **Add the upstream remote**:
   ```bash
   git remote add upstream https://github.com/agbruneau/Fibonacci.git
   ```

The Go module path is `github.com/agbruneau/Fib/CPU`.

## Development Setup

### Prerequisites

- Go **1.26.1** or later (`go.mod` declares `go 1.26.1`, no `toolchain` directive).
- Make (optional, POSIX/WSL only; see Useful Commands).
- A C toolchain (`gcc`/`clang`) with `CGO_ENABLED=1` for `-race` (`scripts/check.sh` requires `-race`, and `scripts/check.ps1` fails hard without it unless `-AllowNoRace` is passed explicitly).

**No tool installation step.** `golangci-lint`, `govulncheck`, `gosec`, and `benchstat` are pinned in [`scripts/tools.env`](scripts/tools.env) and invoked via `go run <pkg>@<version>` so they always compile with your active Go toolchain.

### Setup

```bash
# Download dependencies
make deps

# Verify the setup
make test
# or, on Windows without gcc:
make test-win

# Build the project (-pgo=auto -trimpath, embeds version/commit/date)
make build
```

### Useful Commands

| Command | Description |
| --- | --- |
| `make build` | Build `./build/fibcalc` with `-pgo=auto -trimpath` |
| `make test` | Run all tests with `-race -shuffle=on -count=1 -cover` |
| `make test-short` | Run tests with `-short` |
| `make coverage` | Generate `coverage.html` |
| `make coverage-check` | Enforce the `>= 90.0%` coverage floor via `scripts/check.sh --coverage-only` |
| `make benchmark` | Run benchmarks in `./internal/fib/` |
| `make bench-baseline` | Refresh [`docs/audits/bench-baseline.txt`](docs/audits/bench-baseline.txt) (`FastDoubling\|MatrixExp` across `100K/1M/10M`) |
| `make bench-versioned` | Save a timestamped benchmark snapshot under `build/bench/` |
| `make fuzz-smoke` | Run 30s mutation fuzzing across all **10 fuzz targets** (`arith`, `fib`, `fibc`, `cert`, `cli`) |
| `make stats` | Print canonical package and LOC counts (7 production + 2 test packages) |
| `make lint` | Run `golangci-lint` `v2.15.0` |
| `make security` | Run standalone `gosec -tags purego ./...` (`v2.30.0`) |
| `make vulncheck` | Run `govulncheck ./...` (`v1.7.0`) |
| `make format` | Run `go fmt ./...` and `gofmt -s -w .` |
| `make check` | Run the full POSIX pre-commit gate (`bash scripts/check.sh`) |

> Every `make` target is POSIX/WSL-only. On native Windows, run `powershell -NoProfile -File scripts\check.ps1`.

## Making Changes

### Branch Naming

Use descriptive branch names (`feature/...`, `fix/...`, `docs/...`, `refactor/...`, `perf/...`).

### Commit Messages

Follow [Conventional Commits](https://www.conventionalcommits.org/):

```
<type>(<scope>): <description>
```

Types: `feat`, `fix`, `docs`, `style`, `refactor`, `perf`, `test`, `chore`.

## Pull Request Process

Run both local quality gates before committing or pushing:

```bash
# Linux / macOS / WSL
bash scripts/check.sh

# Windows PowerShell 5.1+
powershell -NoProfile -File scripts\check.ps1
```

Both gates enforce the exact same mandatory pipeline:
1. `go build ./...`
2. Zero AVX-512 `zmm` check (`go tool objdump -gnu -s '^(github\.com/agbruneau/Fib/CPU/|main\.)'` + double negative witness `PROTO-04` and stdlib `AVX512|avx512|ieeeCLMUL`, minimum `20` module symbols)
3. `go vet ./...`
4. `go test -race -shuffle=on -count=1 -coverprofile ... ./...`
5. `golangci-lint run ./...` (`v2.15.0`, strict rules, zero `common-false-positives` preset, zero production exclusions)
6. `go run $GOSEC -tags purego ./...` (`v2.30.0`)
7. Coverage floor `>= 90.0%`
8. `govulncheck ./...` (`v1.7.0`)

### PR Requirements

- [ ] `scripts/check.ps1` and `scripts/check.sh` pass (`Overall: PASS`, coverage `>= 90.0%`)
- [ ] `TestArchitectureLayering` (`7` production + `2` test packages, `7` internal import edges) passes
- [ ] `TestRepoInvariants` (`11/11` invariants) and `TestMarkdownLinksValid` pass
- [ ] Cross-compilation targets (`linux/386`, `linux/arm64`, `windows/arm64`, `darwin/arm64`, `-tags purego -race`) stay green

### Extending Algorithms

`internal/fib` exposes `*fib.Runner`, instantiated with an explicit `*arith.Engine` (`fib.NewRunner(eng)`). There is no global calculator registry or global `sync.Pool` state: every pool, NTT plan cache, and worker budget belongs to `*arith.Engine` or `*fib.Runner`.

## Coding Standards

1. **Package and exported symbol comments**: Every package and exported declaration must carry a Go doc comment. Anti-stutter `revive` rules are strictly enforced in production (never prefix exported names with `Arith*`, `Fib*`, `FIBC*`, `Cert*`, `Certificate*`, or `CLI*`).
2. **Zero `unsafe`, zero `//go:linkname`, zero `//nolint`, zero `#nosec`**: Enforced across both production and `*_test.go` files by `internal/invariants_test.go`.
3. **Zero business `func init()` and zero global mutable/concurrent state**: Enforced by `TestRepoInvariants/NoBusinessInitAndGlobalSync` (strict 2-site allowlist: `gcGlobalMu` in `internal/fib` and `getBinetConstants` `sync.OnceValue` in `internal/cert`).
4. **Unified `[]uint64` representation**: `math/big` is prohibited in `internal/{arith,fib,cli}` and `cmd/fibcalc`, and restricted in `internal/fibc` to private Stage-2 formatting (`sci_fallback.go`), `internal/cert` (832-bit Binet `big.Float`), and `cmd/generate-golden`.
5. **Non-STW memory telemetry**: Use `runtime/metrics` (`/memory/classes/total:bytes`), never `runtime.ReadMemStats` in production.
6. **Language rule**: Narrative documents (`README.md`, `CHANGELOG.md`, `docs/adr/`, `docs/audits/INDEX.md`) are written in French; technical reference documents (`docs/*.md`, `docs/algorithms/`, `docs/architecture/`) and all Go/assembly code and comments are written in English.
7. **Bijective architecture allowlist**: `allowedImports` in [`internal/arch_test.go`](internal/arch_test.go) enumerates all 9 packages (`7` production + `2` test) and all `7` internal import edges. Update [`docs/architecture/dependency-graph.md`](docs/architecture/dependency-graph.md) in the same change whenever edges change.

## Testing Guidelines

### Test Types

1. **Unit & property tests**: `go test -race -shuffle=on -count=1 ./...` (`rapid.Check` via `pgregory.net/rapid` in `arith`, `fib`, `fibc`).
2. **Golden vector tests**: `internal/fib/golden_test.go` validates `fast` and `matrix` against `internal/fib/testdata/fibonacci_golden.json` (26 entries generated by `cmd/generate-golden`).
3. **End-to-end & differential tests**: `test/e2e/e2e_test.go` exercises the compiled `fibcalc` binary; `test/e2e/diff_test.go` runs when `FIBCALC_REF_BIN` is set.
4. **Fuzzing (`10` targets)**:
   - `internal/arith`: `FuzzMul`, `FuzzSqr`, `FuzzNTTMulSqr`
   - `internal/fib`: `FuzzFastDoublingConsistency`, `FuzzMatrixConsistency`, `FuzzFibonacciIdentities`, `FuzzProgressMonotonicity`
   - `internal/fibc`: `FuzzInspectStream`
   - `internal/cert`: `FuzzDecodeJSON`
   - `internal/cli`: `FuzzParseListSpec`

Run mutation fuzzing locally with:

```bash
make fuzz-smoke
```

### Test Coverage

Coverage must remain `>= 90.0%` globally across the module (`make coverage-check`, `scripts/check.sh`, `scripts/check.ps1`).

## Documentation

| File | What belongs there |
| --- | --- |
| `README.md` | Entry point, quick start, CLI flags, architecture summary, verified metrics |
| `CHANGELOG.md` | Chronological release and rewrite history (Keep a Changelog format) |
| `docs/ARCH.md` | Architecture narrative, constants, defaults, and invariants |
| `docs/architecture/` | C4 diagrams, 7-edge dependency graph, data flows, design pattern inventory |
| `docs/adr/NNNN-*.md` | Architectural Decision Records (`0000`–`0019`) |
| `docs/TESTING.md` | Test strategy, golden vectors, 10 fuzz targets, invariants |
| `docs/PERFORMANCE.md` | Benchmarks, ABBA protocol, PGO, ADR-0017/ADR-0018/ADR-0019 measurements |
| `docs/BUILD.md` | Build flags, assembly kernels, cross-compilation, Docker |
| `docs/audits/` | Index and `bench-baseline.txt` |

## Reporting Issues

Include `go version`, OS/arch, reproduction steps, expected vs actual behavior, and relevant logs (`-log-level debug`).

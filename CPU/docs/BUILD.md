# Build Configuration

## Overview

This document covers the build system, compilation options, cross-compilation, and environment configuration for the Fibonacci Calculator. The project uses standard Go tooling with a Makefile for common workflows.

## Quick Start

```bash
# Build the CLI binary
go build -o fibcalc ./cmd/fibcalc

# Build and run with arguments
go run ./cmd/fibcalc -n 1000 -algo fast
```

Do **not** insert `--` before the program's own flags. `--` terminates Go's
flag parsing *and* `fibcalc`'s: everything after it becomes a positional
argument, and `fibcalc` takes none. Since 2026-11-07 a positional argument is
a configuration error (`unexpected argument "-n"`, usage, **exit 4**;
`internal/config/config.go:ParseConfig`, `ExitErrorConfig = 4`). Before, it
was ignored: `fibcalc -- -n 100 -algo bogus` **exited 0** having computed the
default `-n 100000000` with `-algo all` (verified 2026-08-07), and so did
`fibcalc 100`.

The default build produces a statically linked binary for the current platform. No external dependencies are required unless building with GMP support.

## Build Tags

### GMP

The GMP build tag enables the GNU Multiple Precision Arithmetic Library backend, an external reference for the pure-Go calculators. On the 24-thread reference host, multi-core pure-Go `fast` (`8.13 s` Win / `8.78 s` WSL2 at `F(10B)`) runs > 4× faster than `wsl-gmp` (`36.80 s` at `10B`, parallelizing at most two squares via `executeParallel2`) ([algorithms/GMP.md § Performance](algorithms/GMP.md#performance)).

- **Source file**: `internal/fibonacci/calculator_gmp.go`
- **Build tag**: `gmp`

```bash
go build -tags=gmp -o fibcalc ./cmd/fibcalc
```

The GMP calculator auto-registers via `init()` in `calculator_gmp.go`, which
appends to the `taggedRegistrations` list that every `NewDefaultFactory()`
applies — so `-algo gmp` works and `-algo all` compares four calculators:

```go
func init() {
    taggedRegistrations = append(taggedRegistrations, RegisterGMPCalculator)
}
```

#### Platform Requirements

| Platform | Package |
|----------|---------|
| Ubuntu/Debian | `sudo apt-get install libgmp-dev` |
| macOS (Homebrew) | `brew install gmp` |
| Windows | MinGW with GMP, or build under WSL |

### Profile-Guided Optimization (PGO)

PGO uses a CPU profile from a representative workload to guide the compiler toward better optimization decisions. Expected improvement is approximately 5-10% for compute-heavy paths (indicative — measure on your own workload).

- **Profile location**: `cmd/fibcalc/default.pgo`

**PGO is already on by default — there is nothing to opt into.** The profile is
committed to the repository (`.gitignore` ignores `*.pgo` but re-includes this
one explicitly, lines 33-36), and Go's `-pgo=auto` default picks up a
`default.pgo` sitting next to the main package. So the Quick Start command
above already builds an optimized binary. Verified 2026-09-04:
`go build -n ./cmd/fibcalc` embeds
`build -pgo=C:\…\cmd\fibcalc\default.pgo` in the module info. To measure
*without* PGO, pass `-pgo=off`.

The commands below therefore matter only when you want to **refresh** the
profile on your own hardware:

#### PGO Workflow

```bash
# Step 1: Generate CPU profile (runs the BenchmarkFibonacci sub-benchmarks, 5s benchtime, 3 count)
make pgo-profile

# Step 2: Build with PGO
make build-pgo
# or explicitly (equivalent to the implicit -pgo=auto above):
go build -pgo=cmd/fibcalc/default.pgo ./cmd/fibcalc

# Build with PGO disabled, for an A/B measurement
go build -pgo=off -o fibcalc-nopgo ./cmd/fibcalc

# Full workflow (profile + build in one step)
make pgo-rebuild
```

#### PGO Makefile Targets

| Target | Description |
|--------|-------------|
| `pgo-profile` | Generate CPU profile from benchmarks |
| `build-pgo` | Build with PGO optimization |
| `build-pgo-all` | Build linux (amd64 + arm64), windows (amd64 + arm64), and macOS (amd64 + arm64) with PGO (matches `build-all`) |
| `pgo-rebuild` | Full PGO workflow (profile + build) |
| `pgo-check` | Verify PGO profile exists |
| `pgo-clean` | Clean PGO artifacts |

## Vector Arithmetic

The `internal/bigfft` package implements its nine vector arithmetic helpers (`addVV`, `subVV`, `addVW`, `subVW`, `shlVU`, `shrVU`, `addMulVVW`, `addSubVV`, `negVV`) with **zero `unsafe` imports and zero `go:linkname` coupling** to `math/big`:

| File | Responsibility |
|------|---------------|
| `internal/bigfft/arith_amd64.go` / `arith_amd64.s` | Baseline x86-64 assembly (`//go:build amd64 && !purego`, `//go:noescape`, `0 unsafe`, `0 go:linkname`): `addVV`, `subVV`, `addVW`, `subVW`, `shlVU`, `shrVU`, `addMulVVW`, `addSubVV`, `negVV` |
| `internal/bigfft/arith_purego.go` | Pure-Go `math/bits` implementation (`//go:build !amd64 \|\| purego`) used on non-amd64 targets and under `-tags purego` ([PORTABILITY.md § 2.1](PORTABILITY.md#21-internalbigfftarithgo)) |
| `internal/bigfft/arith.go` | `Word` alias and exported test-oracle wrappers `AddVV` / `SubVV` / `AddMulVVW`, portable — no build tags |
| `internal/bigfft/ntt_words_64.go` / `ntt_words_32.go` | Word-size build-tagged (`!386 && !arm && !mips && !mipsle` vs `386 \|\| arm \|\| mips \|\| mipsle`) zero-`unsafe` `big.Word ↔ uint64` adapters for the 3-prime 64-bit NTT engine (`ADR-0017 D2`) — see [PORTABILITY.md § 2.5](PORTABILITY.md#25-internalbigfftntt_words_64go--ntt_words_32go) |
| `internal/fibc/limbs_64.go` / `limbs_32.go` | Word-size build-tagged (`!386 && !arm && !mips && !mipsle` vs `386 \|\| arm \|\| mips \|\| mipsle`) zero-`unsafe` `"FIBC"` v1 binary limb encoder/decoder (pooled `4 KiB` small / `256 KiB` streaming buffers, 4×-unrolled on 64-bit, limb-pairing on 32-bit, `ADR-0017 D5`) — see [PORTABILITY.md § 2.6](PORTABILITY.md#26-internalfibclimbs_64go--limbs_32go) |

The exported wrappers are **not** the hot path: they exist as test oracles for
`arith_test.go`, and each carries a `len(z) == 0` guard. Production code in
`bigfft` calls the unexported kernels directly (see the
doc comment on each wrapper in `arith.go`).

On `amd64`, `arith_amd64.s` uses only baseline x86-64 integer instructions (`ADCQ`, `SBBQ`, `SHLQ`/`SHRQ`/`ORQ`, `MULQ`, `NEGQ`/`NOTQ` — avoiding microcoded variable-count `SHLDQ`/`SHRDQ` that stall on hybrid E-cores) — no AVX/AVX-512 requirement and zero `unsafe`. Runtime CPU feature detection (`golang.org/x/sys/cpu`) lives separately in `internal/config/hardware.go`, used for adaptive threshold heuristics — not by the `bigfft` vector arithmetic above. The module's other use of `golang.org/x/sys` is `x/sys/windows` in `internal/clock/clock_windows.go`, the high-resolution timer ([PORTABILITY.md § 2.4](PORTABILITY.md#24-internalclock)).

## Cross-Compilation

### Build All Platforms

```bash
make build-all
```

This runs `build-linux`, `build-linux-arm64`, `build-windows`, `build-windows-arm64`, and `build-darwin` in sequence.

### Platform-Specific Builds

```bash
# Linux amd64
GOOS=linux GOARCH=amd64 go build -o fibcalc-linux-amd64 ./cmd/fibcalc

# Windows amd64
GOOS=windows GOARCH=amd64 go build -o fibcalc-windows-amd64.exe ./cmd/fibcalc

# macOS amd64
GOOS=darwin GOARCH=amd64 go build -o fibcalc-darwin-amd64 ./cmd/fibcalc

# macOS arm64 (Apple Silicon)
GOOS=darwin GOARCH=arm64 go build -o fibcalc-darwin-arm64 ./cmd/fibcalc
```

### Cross-Compilation Targets

| Target | GOOS | GOARCH | Notes |
|--------|------|--------|-------|
| `build-linux` | linux | amd64 | baseline x86-64 `arith_amd64.s` (`0 unsafe`) |
| `build-linux-arm64` | linux | arm64 | pure-Go `arith_purego.go` (`math/bits`) |
| `build-windows` | windows | amd64 | baseline x86-64 `arith_amd64.s` (`0 unsafe`) |
| `build-windows-arm64` | windows | arm64 | pure-Go `arith_purego.go` (`math/bits`) |
| `build-darwin` | darwin | amd64 + arm64 | `arith_amd64.s` (amd64) / `arith_purego.go` (arm64) |

The wrappers in `arith.go` are portable (no build tags): `amd64` default builds select `arith_amd64.s` (`0 unsafe`, `0 go:linkname`), while non-amd64 targets and `-tags purego` select `arith_purego.go`. Run `make build-all` locally to exercise `linux/arm64`, `darwin/arm64`, and `darwin/amd64` so a latent platform-specific import surfaces immediately. Full matrix and portability contract: [`docs/PORTABILITY.md`](PORTABILITY.md).

Verified 2026-09-04 from a Windows host, running the same six `go build`
invocations `build-all` issues (`GOOS=<os> GOARCH=<arch> go build -trimpath ./cmd/fibcalc`):
`linux/amd64`, `linux/arm64`, `windows/amd64`, `windows/arm64`, `darwin/amd64`
and `darwin/arm64` all exit 0.

## Reproducible Build (Docker / devcontainer)

Two artifacts ship for environment isolation :

### Multi-stage `Dockerfile`

```bash
docker build -t fibcalc:local .
docker run --rm fibcalc:local --help
```

- Stage 1 (`golang:1.26-bookworm` builder) — `CGO_ENABLED=0`; installs `make`
  from apt (the Dockerfile delegates the build to the Makefile, and the
  `golang:*-bookworm` image ships git but not make); builds the static default
  binary (no `gmp` tag). Consumes `cmd/fibcalc/default.pgo` if present.
  *This line said "no `apt` packages installed" until 2026-09-07, which stopped
  being true when the build was delegated to the Makefile.*
- Stage 2 (`gcr.io/distroless/base-debian12` runtime) — ships only the
  linked binary as `nonroot`. Image size < 50 MB (indicative — measure on
  your own image, e.g. `docker images fibcalc:local`).

**Both bases are pinned by digest** (SEC-04, closed 2026-09-07). Each `FROM`
carries its tag *and* the multi-arch index digest; when a reference has both,
the digest is the identity and the tag is a label. The values were resolved on a
CI runner — the only environment with a docker CLI and registry access — and the
`docker` job reprints what each tag points to today, so a difference from the
pinned value is visible in the log. That difference is a report, not a failure:
a pin that no longer matches its tag is the pin working.

Bumping a base image therefore means editing the tag **and** the digest on the
same line. Nothing refreshes them automatically: there is no Dependabot or
Renovate configuration, and `govulncheck` reads the Go module graph, not the
base layer.

The GMP backend needs CGO + `libgmp-dev` and is intentionally out of
scope for this image — the default binary is the intended artifact here,
kept `CGO_ENABLED=0` for a smaller, statically-linked image; build with
GMP locally instead — see [Build Tags § GMP](#gmp) above.

### `.devcontainer/devcontainer.json` (VS Code)

Opening the repo in a VS Code Dev Container loads
`mcr.microsoft.com/devcontainers/go:1.26-bookworm` with `libgmp-dev` and
`build-essential` installed via `postCreateCommand`. `CGO_ENABLED=1` is set in
the container env so `go test -race` works out of the box.

No Go tool is installed there any more (audit PRO-02): `golangci-lint`,
`govulncheck`, `gosec` and `benchstat` are pinned in
[`scripts/tools.env`](../scripts/tools.env) and run via `go run <pkg>@<version>`,
so they are rebuilt with the current toolchain instead of going stale against
it. `staticcheck` was installed and called by nothing; it is gone.

See also [`docs/PORTABILITY.md`](PORTABILITY.md) §4 for per-target build
commands and [`docs/PERFORMANCE.md`](PERFORMANCE.md) for the benchmark
baseline that documents the > 5 % regression budget.

## Version Injection

Version metadata is injected at build time via `-ldflags`:

```bash
go build -ldflags "\
  -X github.com/agbruneau/Fib/CPU/internal/app.Version=$(git describe --tags --always --dirty) \
  -X github.com/agbruneau/Fib/CPU/internal/app.Commit=$(git rev-parse --short HEAD) \
  -X github.com/agbruneau/Fib/CPU/internal/app.BuildDate=$(date -u +%Y-%m-%dT%H:%M:%SZ)" \
  ./cmd/fibcalc
```

The Makefile `build` target handles this automatically. The injected values are available at runtime via the `--version` flag.

| Variable | Source |
|----------|--------|
| `app.Version` | `git describe --tags --always --dirty` |
| `app.Commit` | `git rev-parse --short HEAD` |
| `app.BuildDate` | UTC date in ISO 8601 format |

## Makefile Reference

The Makefile provides targets for building, testing, linting, and maintenance.
`make` alone is not enough: the recipes are **POSIX/WSL only** (they use `[ -f ]`,
`mkdir -p`, `rm -rf`, and `find`/`xargs`/`awk`), as the `Makefile` header states.
On a bare Windows host run them through WSL (`wsl make ...`); the native gate
there is `scripts/check.ps1`.

### Build Targets

| Target | Description |
|--------|-------------|
| `all` | Clean, build, and test |
| `build` | Build for current platform (auto-PGO if profile exists) |
| `build-all` | Build for Linux, Windows, and macOS (amd64 + arm64) |
| `build-linux` | Build for Linux amd64 |
| `build-linux-arm64` | Build for Linux arm64 |
| `build-windows` | Build for Windows amd64 |
| `build-windows-arm64` | Build for Windows arm64 |
| `build-darwin` | Build for macOS amd64 and arm64 |
| `build-pgo` | Build with profile-guided optimization |
| `build-pgo-all` | Build linux (amd64 + arm64), windows (amd64 + arm64), and macOS (amd64 + arm64) with PGO (matches `build-all`) |
| `install` | Install to `$GOPATH/bin` |
| `clean` | Remove build artifacts |

### Test and Quality Targets

| Target | Description |
|--------|-------------|
| `test` | `go test -v -race -cover ./...` (race requires CGO) |
| `test-win` | `go test -v -cover ./...` (no `-race`; Windows / no-CGO hosts) |
| `test-short` | `go test -v -short ./...` |
| `coverage` | Generate `coverage.html` |
| `coverage-check` | Fail if module total coverage drops below 90% |
| `benchmark` | Run benchmarks |
| `lint` | `golangci-lint run ./...` |
| `security` | `gosec ./...` |
| `format` | `go fmt` + `gofmt` |
| `check` | Run the canonical pre-commit gate (`bash scripts/check.sh`): build, vet, `go test -race` + coverage profile, `-tags gmp` step, lint report, 90% coverage floor. No formatting step — run `make format` separately |

### Run Targets

| Target | Description |
|--------|-------------|
| `run` | Build and run |
| `run-fast` | Quick run with `n=1000` |
| `run-calibrate` | Run calibration mode |

### Dependency and Code Generation Targets

| Target | Description |
|--------|-------------|
| `tidy` | `go mod tidy` + verify |
| `deps` | `go mod download` |
| `upgrade` | `go get -u=patch` + tidy (patch level only — name the module for a minor/major bump) |
| `lint` | `golangci-lint` at the version pinned in `scripts/tools.env` |
| `security` | `gosec` at the pinned version |
| `vulncheck` | `govulncheck` at the pinned version (gate step 6) |

### Utility Targets

| Target | Description |
|--------|-------------|
| `stats` | Print package and LOC counts (canonical source for the counts quoted in `docs/ARCH.md`: **24 packages** [`22` prod], **49 edges**) |
| `fuzz-smoke` | Run bounded smoke mutation fuzzing across all 7 fuzz targets (including `FuzzNTTMulSqr`) |
| `bench-baseline` | Refresh `docs/audits/bench-baseline.txt` (regression baseline; fixed flags, benchstat-comparable) |
| `bench-versioned` | Record a benchmark snapshot with Go version and Git revision to `build/bench/` |
| `version` | Display version info |
| `help` | Display all available targets |

## Linting

The project uses `golangci-lint` **v2** with 21 linters plus the `gofmt`
formatter, configured in `.golangci.yml` (schema `version: "2"`).

No installation step: the version is pinned in `scripts/tools.env` and built
from source on demand (audit PRO-02).

```bash
# Run linter
make lint
# or, directly — the version comes from scripts/tools.env
go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0 run ./...
```

The expected state is **zero findings** — the gate treats any non-zero exit as
a failure, findings and toolchain breakage alike. Verified 2026-11-07 with
`golangci-lint v2.15.0` under go1.27.3: `golangci-lint run ./...` prints
`0 issues.` and exits 0. The previous pin, v2.13.2, could no longer analyze the
module under go1.27.3 (stdlib export data version 5).

### Key Limits

| Rule | Limit |
|------|-------|
| Cyclomatic complexity | 15 |
| Cognitive complexity | 30 |
| Function length | 100 lines |
| Function statements | 50 |

These limits are relaxed in `_test.go` files to accommodate table-driven test
patterns, along with `gosec`, `unparam` and `noctx` (the e2e suites spawn
`go build` and the built binary on purpose).

## Continuous Integration

[`../../.github/workflows/ci.yml`](../../.github/workflows/ci.yml) runs on every push and pull request to `main`
(reinstated 2026-09-07, audit PRO-01 / ADR-0012 D1, reversing ADR-0004 §B3 and
ADR-0010 D4, and consolidated at the monorepo root alongside the GPU and interop jobs). CPU jobs:

| Job | What it covers |
|---|---|
| `cpu-gate` (ubuntu + windows) | gofmt, `go mod tidy -diff`, `scripts/check.sh` / `scripts/check.ps1` (build, vet, `go test -race -shuffle=on -count=1`, lint, 90% coverage floor, govulncheck) |
| `cpu-gmp` | `-tags gmp` build/vet/test with libgmp installed — the step that is SKIP on the maintainer's host; then `-algo all` must print four calculators, and Fast Doubling is benchmarked against GMP (artifact `bench-gmp`) |
| `cpu-cross-build` | `GOARCH=386`, `GOARCH=arm`, `GOARCH=arm64`, `windows`/`darwin` compile checks, `go vet` of the whole module (test files included) under `GOARCH=386`; `go test -tags purego -race ./internal/bigfft/ ./internal/fibonacci/` |
| `cpu-docker` | builds the `./CPU` image, asserts the version symbols are injected, runs a calculation |
| `cpu-fuzz` | weekly (and on demand) mutation fuzzing, 120s per target (all 7 fuzz targets) |

Tool versions come from `scripts/tools.env`, the same file the local gates read.

## Local Pre-Commit Checks

The local gate is the fast path; CI is the guarantee. Two gate scripts run the
same core sequence (build, vet, test, lint, 90% coverage floor, govulncheck).
One difference remains: `check.sh` has a step 3b that builds, vets
and tests under `-tags gmp` when the libgmp headers are present
(`scripts/check.sh`, the block headed `step "gmp build tag (-tags gmp)"`);
`check.ps1` has no such step. CI closes that gap on every push.

The race detector is **no longer** one of the differences (audit D4, 2026-09-03):
`check.ps1` probes for `CGO_ENABLED` and a C compiler and adds `-race` when both
are present — verified green on the 21 packages of the time (2026-09-03) on a Windows host. Without a C
toolchain it runs the same suite without `-race`. Re-run 2026-09-07 on this
host (`go1.27.0 windows/amd64`, `CGO_ENABLED=1`, MinGW-W64 gcc 16.1.0):
`go test -race -count=1 ./...` exits 0 with `ok` on all packages (22 packages at that reading; now **24 packages** / `22` production / **49 edges** after adding `internal/fibc` for `"FIBC"` v1 and `internal/oracle` for `TitanCert v1.1`).

```bash
# CGO / Linux / macOS hosts (tests run WITH the race detector)
./scripts/check.sh

# Windows hosts (with -race when CGO and a C compiler are detected, without otherwise)
pwsh ./scripts/check.ps1
```

Every step is a hard gate: build, vet, test, **lint** and the 90% coverage floor.
Lint became blocking in audit GATE-01 (2026-09-03); it had been advisory, which
silently hid the fact that the pinned v1 linter could not run at all under a
go1.27 toolchain. A golangci-lint that is absent, or that exits with a code
other than 1, now fails the script rather than printing `Overall: PASS`. The
Makefile exposes the same building blocks via `make test` / `make test-win` and
`make coverage-check`.

## Shell Completion

Shell completion scripts can be generated for popular shells:

```bash
# Bash
fibcalc -completion bash > /etc/bash_completion.d/fibcalc

# Zsh
fibcalc -completion zsh > ~/.zsh/completions/_fibcalc

# Fish
fibcalc -completion fish > ~/.config/fish/completions/fibcalc.fish

# PowerShell
fibcalc -completion powershell >> $PROFILE
```

The implementation lives in the `internal/cli/completion/` package: three shared
files — `registry.go` (the `flagRegistry` every generator reads), `completion.go`
(the `Generate` shell switch) and `escape.go` (shell escaping) — plus one
generator per shell (`bash.go`, `zsh.go`, `fish.go`, `powershell.go`).
`internal/app/app.go:runCompletion` calls `completion.Generate` directly; the
`cli.GenerateCompletion` wrapper and its `internal/cli/completion_dispatch.go`
file were deleted as a dead 1:1 pass-through (commit `d2aa36a`,
[ADR-0011](adr/0011-audit-2026-09-ponytail.md)).

`Generate` also answers to `"ps"`, but **the CLI does not**: `config.Validate`
accepts only the four names above and rejects the alias before `Generate` is
reached. Verified 2026-09-04 — `fibcalc -completion powershell` emits the
script (exit 0), while `fibcalc -completion ps` exits **4** with:

```
Configuration error: unrecognized completion shell: 'ps'. Valid shells are: bash, zsh, fish, powershell
```

The alias is reachable only by a Go caller using the package API directly
(`internal/cli/completion/completion.go`, the `case "powershell", "ps"` arm).

## Environment Variables

All environment variables use the `FIBCALC_` prefix (except the standard `NO_COLOR`). A `FIBCALC_*` variable is read only when the matching flag is absent from the command line, so the priority is **CLI flags > environment variables > static defaults** — uniformly, the three thresholds included since audit M-03 (see [Threshold Tuning](#threshold-tuning) below).

### Calculation Parameters

| Variable | Description | Default |
|----------|-------------|---------|
| `FIBCALC_N` | Fibonacci index to compute | `100000000` |
| `FIBCALC_ALGO` | Algorithm selection (`fast`, `matrix`, `fft`, `all`) | `all` |
| `FIBCALC_TIMEOUT` | Calculation timeout | `5m` |

### Threshold Tuning

| Variable | Description | Default |
|----------|-------------|---------|
| `FIBCALC_THRESHOLD` | Parallelism activation threshold (bits) | `0` (auto: hardware-adaptive) |
| `FIBCALC_FFT_THRESHOLD` | FFT multiplication threshold (bits) | `0` (auto: hardware-adaptive) |
| `FIBCALC_STRASSEN_THRESHOLD` | Strassen algorithm threshold (bits) | `0` (auto: hardware-adaptive) |

A **value you supply wins over a cached calibration profile** (audit M-03, 2026-09).
`ParseConfig` marks each threshold explicit when it came from the flag *or* from the
matching `FIBCALC_*` variable (`internal/config/config.go:markExplicitThresholds`);
`app.New` then runs `calibration.LoadCachedCalibration` after `ParseConfig`
(`internal/app/app.go:New`), and `applyProfileThresholds` fills only the thresholds
that were left to the tool (`internal/calibration/calibration.go`). Deleting the
profile is no longer necessary to make an explicit threshold stick.

When no valid profile loads, `ApplyAdaptiveThresholds` fills in just the thresholds
still left at `0`: hardware-adaptive estimation (`16,384`/`32,768`, `220,000`/`110,000`, `1,024`/`2,048`), then the static defaults in `internal/fibonacci/constants.go`
(parallelism=16,384, FFT=220,000, Strassen=1,024).

`-1` means **disabled** for `FIBCALC_THRESHOLD` / `FIBCALC_FFT_THRESHOLD` and their
flags (audit H-02) — it is the value calibration stores on hosts where sequential
wins, and validation used to reject it, which silently discarded the calibrated
profile at every start-up. `FIBCALC_STRASSEN_THRESHOLD` does **not** accept `-1`:
its consumer compares `size <= threshold`, so a negative value would force Strassen
on permanently instead of turning it off.

A fresh `--calibrate` / `--auto-calibrate` pass stays outside this rule: you asked
for a measurement, so the measurement is what gets stored and applied.

### Output Control

| Variable | Description | Default |
|----------|-------------|---------|
| `FIBCALC_VERBOSE` | Display detailed value output in $O(1)$ scientific notation (backs `-v`/`-verbose`; not a log-verbosity switch) | `false` |
| `FIBCALC_DETAILS` | Show performance details and $O(1)$ metadata | `false` |
| `FIBCALC_QUIET` | Suppress all non-essential output | `false` |
| `FIBCALC_CALCULATE` | Display the computed Fibonacci value in $O(1)$ scientific notation | `false` |
| `FIBCALC_OUTPUT` | Write result atomically to file path | (none) |
| `FIBCALC_FORMAT` | Output format: `none`, `bin` (`"FIBC"` v1), or `sci` ($O(1)$ scientific) | `none` |
| `FIBCALC_PRECISION` | Significant digits for scientific notation (`1..34`, half-to-even) | `7` |
| `FIBCALC_LIST` | Streaming Fibonacci list (`N`, `A..B`, or `n1,n2,...`) | (none) |
| `FIBCALC_RANGE` | Streaming contiguous inclusive Fibonacci range (`A..B`) | (none) |
| `FIBCALC_TUI` | Launch interactive TUI dashboard | `false` |
| `FIBCALC_TUI_THEME` | TUI palette; `high-contrast` for the accessible variant, empty for the dark default | (dark) |
| `FIBCALC_MACHINE_OUTPUT` | Emit machine-readable output (same as `--machine`) | `false` |
| `FIBCALC_MEMORY_LIMIT` | Memory budget ceiling; pre-flight piecewise estimator (`15.81 GiB` @ 10B, `26.10 GiB` @ 50B, `38.22 GiB` @ 100B) aborts if exceeded, and `0 < limit < 48 GiB` selects automatic Compact NTT mode (`ADR-0017`). Suffix is a **single letter** `K`/`M`/`G`/`T` (case-insensitive), e.g. `4G`, `44G`, `512M`, `1T` — `4GB` is rejected | (unbounded) |
| `FIBCALC_GC_CONTROL` | GC control during calculation: `auto`, `aggressive`, `disabled` | `auto` |
| `FIBCALC_LOG_LEVEL` | Diagnostic log verbosity on stderr: `off`, `error`, `warn`, `info`, `debug` (flag `--log-level`) | `off` |
| `NO_COLOR` | Disable ANSI color output (standard; no `FIBCALC_` prefix) | (unset) |

### Calibration

| Variable | Description | Default |
|----------|-------------|---------|
| `FIBCALC_CALIBRATE` | Run full calibration mode | `false` |
| `FIBCALC_AUTO_CALIBRATE` | Run quick startup calibration | `false` |
| `FIBCALC_CALIBRATION_PROFILE` | Path to calibration profile file | (none) |
| `FIBCALC_PROFILE_MAX_AGE` | Freshness window for a cached profile; beyond it, re-calibration runs (flag `--profile-max-age`) | `168h` (7 d) |

See `.env.example` for a complete reference. The `FIBCALC_*` table above mirrors
`envOverrides` in `internal/config/env.go`, which since 2026-09-07 (audit CFG-02)
is the only reader: `FIBCALC_TUI_THEME` and `FIBCALC_PROFILE_MAX_AGE` used to be
read by `internal/ui` and `internal/calibration` outside the flag precedence chain.

## Related Documentation

- [PERFORMANCE.md](PERFORMANCE.md) -- Optimization techniques and benchmark results
- [CALIBRATION.md](CALIBRATION.md) -- Automatic threshold calibration system
- [TESTING.md](TESTING.md) -- Test strategy and execution

## Troubleshooting

<!-- Moved here from README.md on 2026-09-07 (audit DOC-03). Every entry is a
build- or tooling-level symptom, which is this document's subject. -->

| Symptom | Cause / remedy |
|---|---|
| `-race` fails: "cgo: C compiler not found" | The race detector requires gcc/clang. On Windows: WSL (`wsl go test -race ./...`) or `make test-win` (no race). |
| `go test -bench=.` runs nothing under PowerShell | PowerShell parsing quirk: use `-bench=BenchmarkFibonacci` (explicit prefix). |
| Build tag `gmp`: "gmp.h: No such file" | Install the headers: `sudo apt-get install libgmp-dev` (Linux/WSL). Without them, step 3b of `check.sh` is cleanly skipped (SKIP). |
| `bash scripts/check.sh`: "syntax error near `$'{\r'`" | CRLF line endings (checkout older than the `*.sh eol=lf` pin): `git checkout -- scripts/check.sh` or `sed -i 's/\r$//' scripts/check.sh`. |
| The TUI does not start | `-tui` requires an interactive terminal (TTY); unavailable in pipes/CI. |
| Computation interrupted at 5 minutes | Default `-timeout 5m` — raise it, e.g. `-timeout 30m`. |

# Build Configuration

## Overview

This document covers prerequisites, the build system, native Plan 9 assembly kernels, Profile-Guided Optimization (PGO), cross-compilation, static analysis / quality gates, and reproducible container builds for FibCalc (`github.com/agbruneau/Fib/CPU`).

## Prerequisites

- **Go `1.26.1`+** ([`go.mod`](../go.mod) declares `go 1.26.1` with zero `toolchain` directive; direct dependencies are capped at `golang.org/x/sync v0.22.0`, `golang.org/x/sys v0.47.0`, and test-only `pgregory.net/rapid v1.3.0`).
- **C toolchain (`gcc` or `clang`) with `CGO_ENABLED=1`** when running `-race` tests (mandatory in [`scripts/check.sh`](../scripts/check.sh) and default in [`scripts/check.ps1`](../scripts/check.ps1); release binaries build with `CGO_ENABLED=0`).
- **GNU Make (optional, POSIX/WSL only)**: every recipe in [`Makefile`](../Makefile) uses POSIX shell syntax. On native Windows, run `go` directly or invoke [`scripts/check.ps1`](../scripts/check.ps1).
- **Zero manual linter installation**: `golangci-lint`, `govulncheck`, `gosec`, and `benchstat` are pinned in [`scripts/tools.env`](../scripts/tools.env) and executed via `go run <pkg>@<version>`.

## Quick Start

```bash
# Build the CLI binary (automatically consumes cmd/fibcalc/default.pgo via -pgo=auto)
go build -pgo=auto -trimpath -o fibcalc ./cmd/fibcalc

# Build and run
go run ./cmd/fibcalc -n 1000 -algo fast
```

Do **not** insert `--` before flags: everything after `--` is parsed as a positional argument, and positional arguments fail with exit code `4` (`ERR_USAGE`). Under native Windows, pass `-o fibcalc.exe` and invoke `.\fibcalc.exe`.

## Makefile Targets (POSIX / WSL2)

| Target | Artifact / Effect | Technical Details |
|---|---|---|
| `make build` | `./build/fibcalc` | `go build` with `-pgo=auto -trimpath` and `-ldflags="-s -w -X main.{Version,Commit,BuildDate}=..."` |
| `make build-pgo` | `./build/fibcalc` | Runs `pgo-check` then builds with `-pgo=auto -trimpath` |
| `make build-all` / `make build-pgo-all` | 6 platform binaries under `./build/` | `linux/{amd64,arm64}`, `windows/{amd64,arm64}`, `darwin/{amd64,arm64}` |
| `make pgo-profile` / `make pgo-rebuild` | `cmd/fibcalc/default.pgo` | Profiles `BenchmarkFibonacci/(FastDoubling\|MatrixExp)` (`-benchtime=5s -count=3`) in `./internal/fib/` |
| `make test` / `make test-win` / `make test-short` | Test execution | `-race -shuffle=on -count=1 -cover ./...` (or no `-race` / `-short`) |
| `make coverage` / `make coverage-check` | `coverage.html` / `>= 90.0%` gate | `coverage-check` delegates to `bash scripts/check.sh --coverage-only` |
| `make fuzz-smoke` | 10 fuzz targets × 30s | Mutation fuzzing across `arith` (3), `fib` (4), `fibc` (1), `cert` (1), `cli` (1) |
| `make benchmark` / `make bench-baseline` / `make bench-versioned` | Benchmarks & [`docs/audits/bench-baseline.txt`](audits/bench-baseline.txt) | `bench-baseline` discards `1x` warm-up then runs `-count=8 -benchtime=3x` on `100K/1M/10M` |
| `make lint` / `make security` / `make vulncheck` | Static analysis | `golangci-lint`, `gosec -tags purego ./...`, `govulncheck ./...` from [`scripts/tools.env`](../scripts/tools.env) |
| `make check` | Full local gate | Delegates to `bash scripts/check.sh` |
| `make stats` | Package & LOC counts | Canonical count of packages and production/test Go LOC |
| `make format` / `make tidy` / `make clean` | Hygiene | `go fmt` + `gofmt -s -w .`, `go mod tidy && verify`, remove `./build/` & profiles |

## Profile-Guided Optimization (PGO)

`cmd/fibcalc/default.pgo` (`253,372` bytes, generated during J7 qualification and ABBA-validated at `-2.59%` geomean vs `-pgo=off`) is committed to the repository and consumed automatically via `-pgo=auto` in both [`Makefile`](../Makefile) and [`Dockerfile`](../Dockerfile). Pass `-pgo=off` for A/B comparisons.

```bash
# Regenerate profile from ./internal/fib/ benchmarks (FastDoubling|MatrixExp)
make pgo-profile

# Build with PGO (verifies default.pgo exists first)
make build-pgo

# Build without PGO
go build -pgo=off -trimpath -o fibcalc-nopgo ./cmd/fibcalc
```

## Vector Arithmetic & Assembly Kernels (`internal/arith`)

All multi-word arithmetic and 3-prime 64-bit NTT/Garner kernels reside in `internal/arith` with **zero `unsafe`**, **zero `//go:linkname`**, and **zero AVX-512 `zmm` instructions** (**61** assembly `TEXT` symbols total across `amd64` and `arm64`):

| File(s) | Build Tag / Role |
|---|---|
| `internal/arith/arith_ref.go`, `ntt_ref.go` | Always-compiled pure-Go `math/bits` reference implementations (**10** arithmetic + **20** NTT/Garner kernels) |
| `internal/arith/arith_amd64.s`, `ntt_amd64.s`, `kernels_amd64.go` | `amd64 && !purego`: **11** multi-word arithmetic kernels (`addVV`, `subVV`, `addVW`, `subVW`, `shlVU`, `shrVU` with `s int`, `addMulVVW`, `mulAddVWW`, 8× `MULXQ`/`ADCXQ`/`ADOXQ` `addMulVVWBMI2`, `addSubVV`, `negVV`) + **20** BMI2/ADX NTT & 192-bit Garner kernels (`cpu.X86.HasBMI2 && cpu.X86.HasADX`) |
| `internal/arith/arith_arm64.s`, `ntt_arm64.s`, `kernels_arm64.go` | `arm64 && !purego`: **10** baseline ARMv8 multi-word kernels (`addVV`, `subVV`, `addVW`, `subVW`, `shlVU`, `shrVU`, `addMulVVW`, `mulAddVWW`, `addSubVV`, `negVV`; preserves `R18`/`R28`) + **20** ARMv8 NTT & 192-bit Garner kernels |
| `internal/arith/kernels_purego.go` | `(!amd64 && !arm64) \|\| purego`: binds `Engine` dispatch tables directly to `arith_ref.go` / `ntt_ref.go` |

Dispatch tables (`arithOps`, `nttOps`) are resolved per `*arith.Engine` instance inside `NewEngine(cfg)` (honoring `EngineConfig.ForcePureGo`) with zero package-level mutable state. To build a strictly pure-Go binary on any architecture, pass `-tags purego`:

```bash
go build -tags purego -trimpath -o fibcalc-purego ./cmd/fibcalc
```

## Cross-Compilation

```bash
make build-all       # builds linux/{amd64,arm64}, windows/{amd64,arm64}, darwin/{amd64,arm64}
```

Standalone cross-builds (`CGO_ENABLED=0`) verified in local portability gates (`windows/amd64`, `-tags purego -race`, `linux/386`, `linux/arm64`, `windows/arm64`, `darwin/amd64`, `darwin/arm64`):

```bash
GOOS=linux   GOARCH=386   CGO_ENABLED=0 go build ./...
GOOS=linux   GOARCH=arm64 CGO_ENABLED=0 go build -pgo=auto -trimpath -o build/fibcalc_linux_arm64 ./cmd/fibcalc
GOOS=windows GOARCH=arm64 CGO_ENABLED=0 go build -pgo=auto -trimpath -o build/fibcalc_windows_arm64.exe ./cmd/fibcalc
GOOS=darwin  GOARCH=amd64 CGO_ENABLED=0 go build -pgo=auto -trimpath -o build/fibcalc_darwin_amd64 ./cmd/fibcalc
GOOS=darwin  GOARCH=arm64 CGO_ENABLED=0 go build -pgo=auto -trimpath -o build/fibcalc_darwin_arm64 ./cmd/fibcalc
```

Full OS/arch matrix, fallback behavior, and 32-bit bounds: [`PORTABILITY.md`](PORTABILITY.md).

## Quality Gates, Linters & Pinned Tools

Both [`scripts/check.sh`](../scripts/check.sh) (Linux/macOS/WSL2) and [`scripts/check.ps1`](../scripts/check.ps1) (Windows PowerShell 5.1+) execute the exact same 8-step mandatory pipeline:

1. `go build ./...`
2. **Zero AVX-512 `zmm` check (`amd64`)**: compiles `./cmd/fibcalc`, runs `go tool objdump -gnu -s '^(github\.com/agbruneau/Fib/CPU/|main\.)'` requiring `>= 20` module symbols and `0` `zmm`/`Z0..31` registers, gated by a double negative witness (synthetic `PROTO-04` + real stdlib `AVX512|avx512|ieeeCLMUL`).
3. `go vet ./...`
4. `go test -race -shuffle=on -count=1 -coverprofile <temp> ./...` (includes `TestArchitectureLayering`, `TestRepoInvariants`, and `TestMarkdownLinksValid`; Windows accepts explicit `-AllowNoRace` if no C compiler is installed).
5. `golangci-lint run ./...` using [`.golangci.yml`](../.golangci.yml) (v2 config: 21 enabled linters including `govet` enable-all minus `fieldalignment`, `staticcheck`, `revive`, `gocyclo` 15, `gocognit` 30, `funlen` 100/50, `gocritic`, `gosec`, `nolintlint`, plus `gofmt`; zero `common-false-positives` preset and zero `//nolint` / `#nosec` comments).
6. Standalone `gosec -tags purego ./...`.
7. Statement coverage floor `>= 90.0%` (`LC_ALL=C` / `InvariantCulture`).
8. `govulncheck ./...`.

Pinned tool versions in [`scripts/tools.env`](../scripts/tools.env) (kept synchronized across the monorepo):

| Tool | Pinned Package & Version |
|---|---|
| `GOLANGCI_LINT` | `github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0` |
| `GOVULNCHECK` | `golang.org/x/vuln/cmd/govulncheck@v1.7.0` |
| `GOSEC` | `github.com/securego/gosec/v2/cmd/gosec@v2.30.0` |
| `BENCHSTAT` | `golang.org/x/perf/cmd/benchstat@v0.0.0-20260825160852-19be9d8e6c70` |

## Reproducible Container & Dev Container

### Multi-stage [`Dockerfile`](../Dockerfile)

- **Builder stage**: `FROM --platform=$BUILDPLATFORM golang:1.26-bookworm@sha256:9fdc884aacc3bec89b20ffc69f4bb369c78210e3e4f600387b5128b12c199f81`, `CGO_ENABLED=0`, builds with `-pgo=auto -trimpath -buildvcs=false` and `-ldflags="-s -w -X main.Version=${VERSION} -X main.Commit=${COMMIT} -X main.BuildDate=${BUILD_DATE}"` (parity with [`Makefile`](../Makefile) enforced mechanically by `DockerfileMakefileLdflagsParity`).
- **Runtime stage**: `gcr.io/distroless/base-debian12@sha256:fabbf1c0c357a3d42550111351daed089b20a2c954df13ee2fcff60602515e84`, shipping `/usr/local/bin/fibcalc` plus [`LICENSE`](../LICENSE) and [`NOTICE`](../NOTICE) under `/usr/share/doc/fibcalc/`, running as `USER nonroot:nonroot`.

```bash
SOURCE_DATE_EPOCH="$(git log -1 --pretty=%ct)"
BUILD_DATE="$(date -u -d "@${SOURCE_DATE_EPOCH}" +%Y-%m-%dT%H:%M:%SZ)"
docker buildx build --platform linux/amd64,linux/arm64 \
  --build-arg VERSION="$(git describe --tags --always --dirty)" \
  --build-arg COMMIT="$(git rev-parse --short HEAD)" \
  --build-arg BUILD_DATE="${BUILD_DATE}" \
  -t fibcalc:local .
```

### [`.devcontainer/devcontainer.json`](../.devcontainer/devcontainer.json)

Uses `mcr.microsoft.com/devcontainers/go:1.26-bookworm` with `build-essential`, `CGO_ENABLED=1` (for `-race`), and `GOFLAGS=-trimpath`. All Go tools are pinned in [`scripts/tools.env`](../scripts/tools.env) and run via `go run <pkg>@<version>` with `go.toolsManagement.autoUpdate: false`.

## Version Injection

Link-time metadata variables live in [`cmd/fibcalc/main.go`](../cmd/fibcalc/main.go) (`main.Version`, `main.Commit`, `main.BuildDate`) and are printed in the 5-line block by `fibcalc --version` / `-version` / `-V`.

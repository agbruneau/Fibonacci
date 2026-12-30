# Build Configuration

## Overview

This document covers the build system, native assembly kernels, Profile-Guided Optimization (PGO), cross-compilation, and container builds for FibCalc (`github.com/agbruneau/Fib/CPU`).

## Quick Start

```bash
# Build the CLI binary (automatically uses cmd/fibcalc/default.pgo via -pgo=auto)
go build -pgo=auto -trimpath -o fibcalc ./cmd/fibcalc

# Build and run
go run ./cmd/fibcalc -n 1000 -algo fast
```

Do **not** insert `--` before flags: everything after `--` is parsed as a positional argument, and positional arguments fail with exit code `4` (`ERR_USAGE`). Under native Windows, pass `-o fibcalc.exe`.

## Profile-Guided Optimization (PGO)

`cmd/fibcalc/default.pgo` (`253,372` bytes, generated fresh during J7 qualification) is committed to the repository and automatically consumed by `-pgo=auto` in both [`Makefile`](../Makefile) and [`Dockerfile`](../Dockerfile). To disable PGO for A/B comparison, pass `-pgo=off`.

```bash
# Regenerate profile from ./internal/fib/ benchmarks (FastDoubling|MatrixExp)
make pgo-profile

# Build with PGO
make build-pgo

# Build without PGO
go build -pgo=off -trimpath -o fibcalc-nopgo ./cmd/fibcalc
```

## Vector Arithmetic & Assembly Kernels (`internal/arith`)

All multi-word arithmetic and 3-prime 64-bit NTT/Garner kernels reside in `internal/arith` with **zero `unsafe`**, **zero `//go:linkname`**, and **zero AVX-512 `zmm` instructions**:

| File | Build Tag / Role |
|---|---|
| `internal/arith/arith_ref.go`, `ntt_ref.go` | Always-compiled pure-Go `math/bits` reference implementations (10 arithmetic + 20 NTT/Garner kernels) |
| `internal/arith/arith_amd64.s`, `ntt_amd64.s`, `kernels_amd64.go` | `amd64 && !purego`: **11** multi-word arithmetic kernels (including `addMulVVWBMI2` 8× `MULXQ`/`ADCXQ`/`ADOXQ` and `s int` shifts) + **20** BMI2/ADX NTT & 192-bit Garner kernels (`cpu.X86.HasBMI2 && cpu.X86.HasADX`) |
| `internal/arith/arith_arm64.s`, `ntt_arm64.s`, `kernels_arm64.go` | `arm64 && !purego`: **10** baseline ARMv8 multi-word kernels (9 baseline + `mulAddVWW`, preserving `R18`/`R28`) + **20** ARMv8 NTT & Garner kernels |
| `internal/arith/kernels_purego.go` | `(!amd64 && !arm64) \|\| purego`: binds `Engine` dispatch tables to `arith_ref.go` / `ntt_ref.go` |

Dispatch tables (`arithOps`, `nttOps`) are resolved per `*arith.Engine` instance in `NewEngine(cfg)` (respecting `EngineConfig.ForcePureGo`) with zero package-level mutable state.

## Cross-Compilation

```bash
make build-all
```

Supported compilation targets verified in CI/local gates (`windows/amd64`, `-tags purego -race`, `linux/386`, `linux/arm64`, `windows/arm64`, `darwin/arm64`):

```bash
GOOS=linux GOARCH=386 CGO_ENABLED=0 go build ./...
GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -pgo=auto -trimpath -o build/fibcalc_linux_arm64 ./cmd/fibcalc
GOOS=windows GOARCH=arm64 CGO_ENABLED=0 go build -pgo=auto -trimpath -o build/fibcalc_windows_arm64.exe ./cmd/fibcalc
GOOS=darwin GOARCH=arm64 CGO_ENABLED=0 go build -pgo=auto -trimpath -o build/fibcalc_darwin_arm64 ./cmd/fibcalc
```

Full matrix and 32-bit notes: [`PORTABILITY.md`](PORTABILITY.md).

## Reproducible Container & Dev Container

### Multi-stage `Dockerfile`

- **Builder stage**: `FROM --platform=$BUILDPLATFORM golang:1.26-bookworm@sha256:9fdc884aacc3bec89b20ffc69f4bb369c78210e3e4f600387b5128b12c199f81`, `CGO_ENABLED=0`, builds with `-pgo=auto -trimpath -buildvcs=false` and `-ldflags="-s -w -X main.Version=${VERSION} -X main.Commit=${COMMIT} -X main.BuildDate=${BUILD_DATE}"` (parity enforced by `DockerfileMakefileLdflagsParity`).
- **Runtime stage**: `gcr.io/distroless/base-debian12@sha256:fabbf1c0c357a3d42550111351daed089b20a2c954df13ee2fcff60602515e84`, shipping `/usr/local/bin/fibcalc` plus `LICENSE` and `NOTICE` under `/usr/share/doc/fibcalc/`, running as `USER nonroot:nonroot`.

```bash
SOURCE_DATE_EPOCH="$(git log -1 --pretty=%ct)"
BUILD_DATE="$(date -u -d "@${SOURCE_DATE_EPOCH}" +%Y-%m-%dT%H:%M:%SZ)"
docker buildx build --platform linux/amd64,linux/arm64 \
  --build-arg VERSION="$(git describe --tags --always --dirty)" \
  --build-arg COMMIT="$(git rev-parse --short HEAD)" \
  --build-arg BUILD_DATE="${BUILD_DATE}" \
  -t fibcalc:local .
```

### `.devcontainer/devcontainer.json`

Uses `mcr.microsoft.com/devcontainers/go:1.26-bookworm` with `build-essential` and `CGO_ENABLED=1` for `-race`. All Go linters and scanners (`golangci-lint`, `govulncheck`, `gosec`, `benchstat`) are pinned in [`scripts/tools.env`](../scripts/tools.env) and run via `go run <pkg>@<version>`.

## Version Injection

Link-time version variables live in `cmd/fibcalc/main.go` (`main.Version`, `main.Commit`, `main.BuildDate`) and are printed by `fibcalc --version`.

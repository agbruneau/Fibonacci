# Portability — FibCalc

Reference document for the supported OS/arch matrix, the platform
*fallbacks*, and the per-target build chain. Audit-PRD P1-09 /
E10-R5 / Sprint S4-T5.

## 1. Supported matrix

| OS | Architecture | CGO | Race detector | Local verification |
|---|---|---|---|---|
| Linux | amd64 | ✅ required for `-race` and `gmp` | ✅ via gcc | `make test` / `scripts/check.sh` (native race + CI `cpu-gate`) |
| Linux | arm64 | ✅ native in CI (`cpu-arm64`) / ❌ cross-compile | ✅ native in CI (`ubuntu-24.04-arm`) | CI `cpu-arm64` (`-race` + purego parity through `F(10M)`) & `make build-all` |
| Windows | amd64 | ✅ required for `-race` (via MinGW) | ✅ via MinGW gcc if installed | `make test` or `go test -race` |
| Windows | arm64 | ❌ disabled when cross-compiling | ❌ (cross-compile only) | `make build-windows-arm64` (build only) |
| macOS | amd64 | ✅ for `-race` | ✅ via clang | `make test` (native race) |
| macOS | arm64 (Apple Silicon) | ❌ disabled when cross-compiling | ❌ (cross-compile only) | `make build-all` (build only) |
| WASI / js | — | — | — | not supported — `go build ./...` fails in the third-party TUI stack (see §6) |

**32-bit: compiles and passes `go vet` locally, not distributed.** Since 2026-09-07
(audit TYP-01), `GOOS=linux GOARCH=386 go build ./...`, `GOARCH=arm` and
`GOARCH=arm64` all exit 0 *(formerly guarded by `.github/workflows/ci.yml`, job
`cpu-cross-build`, removed in `e4603dc`; verify locally via `GOARCH=386 go build ./...`
and `go vet ./...`, alongside [`../scripts/check.sh`](../scripts/check.sh) /
[`../scripts/check.ps1`](../scripts/check.ps1); the `arm` step was missing
until 2026-11-07, although this paragraph already claimed it)*. Since
2026-11-07 the same job also runs `GOOS=linux GOARCH=386 go vet ./...`, which
type-checks the test files: three 64-bit constants had kept
`internal/bigfft`'s tests from compiling on 386 while the build step stayed
green. The full suite, `GOARCH=386 go test -count=1 ./...` (`24/24` packages), passed on
a Windows amd64 host (which runs 386 binaries natively) on 2026-11-07 and was
re-verified green across all 24 packages on **2026-12-28** after fixing four
64-bit word/heap assumptions in `config`, `fibc`, `fibonacci`, and `oracle`
tests; CI checks compilation and `go vet`, not 32-bit execution.

What blocked it was not a design limit but a **compile
error**: `maxReasonableWords = 1 << 60`, declared twice
(`internal/fibonacci/memory/arena.go` and `internal/fibonacci/fastdoubling.go`),
does not fit in a 32-bit `int`. The constant is now single and
relative to the word size:
`memory.MaxReasonableWords = 1 << (bits.UintSize - 4)`, i.e. the same value
`1 << 60` on 64 bits. The `float64 → int` conversion guard in
`acquireSizingForN` now compares against `math.MaxInt` rather than `math.MaxInt64`,
which overflows at 2³¹ on these targets.

**What "compiles" does not mean.** No 32-bit target is built
by `make build-all`, none is tested by CI, and the useful range there is bounded by
the 4 GiB address space: the arena caps at `1 << 28` words, and an n whose
memory estimate exceeds 4 GiB (`memory.AddressableHeapBytes`; F(10^9) already
does) is refused with a configuration error before it starts. The CI job checks compilation, not
behavior. The mention of `386` in §2.2 describes only the
`runtime.GOARCH` branch of `DetectHardwareHeuristic()`; it is not a
statement of support.

## 2. Platform fallbacks

### 2.1 `internal/bigfft/arith.go`

- `arith.go` (portable, no build tag): defines `type Word = big.Word` and the
  exported test-oracle wrappers `AddVV`, `SubVV`, `AddMulVVW`.
- **Native amd64 kernels** (`internal/bigfft/arith_amd64.go` +
  `internal/bigfft/arith_amd64.s`, `//go:build amd64 && !purego`): implements
  `addVV`, `subVV`, `addVW`, `subVW`, `shlVU`, `shrVU`, `addMulVVW`, `addSubVV`,
  `negVV` using baseline x86-64 instructions (`ADCQ`, `SBBQ`, `SHLQ`/`SHRQ`/`ORQ`,
  `MULQ`, `NEGQ`/`NOTQ`) with `//go:noescape`, **zero `unsafe` imports**, and
  **zero `go:linkname`**.
- **Native amd64 NTT & 192-bit Garner kernels** (`internal/bigfft/ntt_dispatch_amd64.go` +
  `internal/bigfft/ntt_kernels_amd64.s`, `//go:build amd64 && !purego`, [ADR-0018](adr/0018-ntt-asm-amd64-arm64.md)):
  dispatches at runtime via `golang.org/x/sys/cpu` (`HasBMI2 && HasADX`) to 20
  BMI2/ADX assembly kernels (`MULXQ`, `ADCXQ`/`ADOXQ`, branchless `LEAQ`+`CMOV`,
  **zero AVX-512 `zmm`** enforced by `scripts/check.sh` step `1b`), falling back
  automatically to `ntt_*Ref` on older x86-64 CPUs.
- **Native arm64 kernels** ([ADR-0018](adr/0018-ntt-asm-amd64-arm64.md)):
  `internal/bigfft/arith_arm64.go` + `arith_arm64.s` (`//go:build arm64 && !purego`)
  provides exact 9-kernel parity with `arith_amd64.s`, and
  `ntt_dispatch_arm64.go` + `ntt_kernels_arm64.s` provides 20 baseline ARMv8
  (`MUL`/`UMULH`/`ADDS`/`ADCS`/`SUBS`/`SBCS`/`CSEL`) NTT & 192-bit Garner
  kernels. Validated with `-race` and purego parity through `F(10M)` on the
  native ARM64 CI runner (`cpu-arm64`, `ubuntu-24.04-arm`).
- **Pure-Go fallback** (EVAL-21): `internal/bigfft/arith_purego.go` and
  `internal/bigfft/ntt_kernels_generic.go` (`//go:build (!amd64 && !arm64) || purego`)
  implement the same arithmetic and NTT/Garner kernels in pure Go with
  `math/bits`. Built automatically on non-amd64/non-arm64 targets (`386`, `arm`,
  `riscv64`, `ppc64le`, etc.) and explicitly on `amd64`/`arm64` under
  `-tags purego`. `go test -tags purego -race ./internal/bigfft/ ./internal/fibonacci/`
  passes cleanly.

**Consequence**: `linux/arm64`, `windows/arm64`, and `darwin/arm64` binaries
ship native ARMv8 assembly kernels with full parity against `amd64` and
`-tags purego`; only 32-bit/other targets or explicit `-tags purego` builds
fall back to pure Go.

### 2.2 `internal/config/hardware.go`

- No `//go:build`: `DetectHardwareHeuristic()` branches at run time on
  `runtime.GOARCH` and consults `golang.org/x/sys/cpu` (`HasAVX512F`,
  `HasAVX2`) only for `amd64`/`386`; every other architecture stays at
  `SIMDNone`. **No code path in `internal/bigfft` depends on `SIMDKind`** (AVX2/AVX-512
  are never used — `0 zmm`); separately, `internal/bigfft/ntt_dispatch_amd64.go`
  consults `cpu.X86.HasBMI2 && cpu.X86.HasADX` to enable its 20 scalar BMI2/ADX
  NTT/Garner kernels (`ADR-0018`). The `DetectHardwareHeuristic()` result has two
  consumers, both in `internal/config`:
  - `HeuristicKey()` (`hardware.go:HardwareHeuristic.HeuristicKey`) /
    `CurrentHardwareHeuristicKey()` (`hardware.go:CurrentHardwareHeuristicKey`) —
    calibration profile invalidation (a profile calibrated on a different SIMD
    class is rejected).
  - **The three adaptive threshold estimators** in `internal/config/thresholds.go`
    no longer subtract SIMD offsets (`PERF-05`, `PERF-14`, `ANOM-07`):
    `estimateParallelThresholdForHeuristic` uses CPU count only
    (`0` for 1 CPU, `16,384` for `2–16` CPUs, `32,768` for `> 16` CPUs),
    `estimateFFTThresholdForHeuristic` uses machine word size only
    (`220,000` bits on 64-bit, `110,000` bits on 32-bit), and
    `estimateStrassenThresholdForHeuristic` uses CPU count only
    (`1,024` bits for `>= 4` CPUs, `2,048` bits for `< 4` CPUs).
- On non-amd64/386 architectures, no advanced SIMD detection;
  only the `NumCPU`/`GOARCH` classification applies.

### 2.3 GMP backend (`build tag gmp`)

- Enabled via `go build -tags gmp`; requires `libgmp-dev` at build
  and run time.
- Disabled by default. The `Dockerfile` (production image) builds with
  `CGO_ENABLED=0` and zero `apt-get` installs (`STR-02`, no `gcc` or `libgmp-dev`), so it
  cannot build this backend.
  Only `.devcontainer/devcontainer.json` installs `libgmp-dev` (development
  workstation); the `gmp` tag must then be added explicitly to the
  local build command.

### 2.4 `internal/clock`

- `clock_windows.go` (`//go:build windows`) calls the typed
  `golang.org/x/sys/windows.GetSystemTimePreciseAsFileTime(&ft)` API
  (100 ns tick resolution interpolated from QPC, **zero `unsafe`**). On Windows
  the runtime clock (`time.Now`, monotonic and wall readings alike) steps by
  about 0.5 ms (512–531 µs measured on the reference host): a shorter interval
  reads as 0, a longer one is rounded to a multiple of the step.
- `clock_other.go` (`//go:build !windows`) is a thin wrapper over the
  runtime's monotonic clock, already fine-grained there.
- Scope ([ADR-0014 D1](adr/0014-suivi-2026-10-decisions.md)): displayed
  calculation durations, the micro-benchmark loop
  and the calibration sweeps. Deadlines, timeouts and timestamps stay on
  `time`.
- `TestResolution` (`clock_test.go`) fails if the smallest observable step
  exceeds 50 µs; the CI `cpu-gate` job runs it on `windows-latest`.

### 2.5 `internal/bigfft/ntt_words_64.go` & `ntt_words_32.go`

- Split by machine word width (`ADR-0017 D2`) with **zero `unsafe`**:
  - `ntt_words_64.go` (`//go:build !386 && !arm && !mips && !mipsle`): maps one
    64-bit `big.Word` directly to one `uint64` NTT limb and stores prime-1
    residues and final Garner output **in place** inside the destination
    `[]big.Word` buffer in 512-word stack tiles (avoiding an extra `~8 GiB`
    copy at `F(100B)`).
  - `ntt_words_32.go` (`//go:build 386 || arm || mips || mipsle`): pairs two
    32-bit `big.Word` limbs into each `uint64` NTT limb (`nttReadU64`,
    `nttWordSplit`, `nttWordOffsetForU64`) and unpacks `[]uint64` residues back
    to `[]big.Word` on `finalizeWords()`.
- Verified green under `GOARCH=386` and `-tags purego`.

### 2.6 `internal/fibc/limbs_64.go` & `limbs_32.go`

- Split by the same word-size build tags (`ADR-0017 D5`) with **zero `unsafe`**
  and strict little-endian canonical wire format (`"FIBC"` v1 and `"LUCC"` v1):
  - `limbs_64.go` (`//go:build !386 && !arm && !mips && !mipsle`): streams
    `big.Word` slices in `256 KiB` buffers (`4,096`-word batches) using a
    `4×`-unrolled `encodeWordsLE64` loop over `binary.LittleEndian.PutUint64`.
  - `limbs_32.go` (`//go:build 386 || arm || mips || mipsle`): packs pairs of
    32-bit `big.Word` limbs into `uint64_le` on write (`32 KiB` stack buffer)
    and splits `uint64_le` back into two 32-bit words on read (`appendLimbsAsWords`),
    trimming any trailing zero high word (`finalizeBigIntWords`).

## 3. Race detector

The Go race detector requires CGO. The canonical `make test` target runs
`go test -race`, which therefore needs a C compiler:

- **Linux + macOS**: CGO via native gcc/clang. `make test` (with `-race`)
  works out of the box.
- **Windows**: CGO via MinGW if the contributor installs it locally.
  Otherwise, `make test` fails for lack of gcc. On a plain Windows workstation
  without gcc, use the target without `-race`, **`make test-win`** (equivalent to
  `go test -v -cover ./...`). `-race` remains **recommended**: run it
  via WSL or on a Linux/macOS workstation.
- **`scripts/check.ps1` requires `-race` by default** (2026-09-03,
  [ADR-0010 D4](adr/0010-audit-2026-09-decisions.md), hardened by `PRE-13`): it probes `CGO_ENABLED=1`
  and the presence of a C compiler (`gcc`/`clang`), enables `-race` when both are
  present — verified green on Windows (`go test -race -shuffle=on -count=1 ./...` exits 0 with no *data race*; the module now spans **24 packages** / **49 edges** including `internal/fibc` and `internal/oracle`, up from 22 at the 2026-10-11 reading) — and **fails hard** when unavailable unless the caller explicitly passes `-AllowNoRace`.

> Summary: `make test` = full suite with `-race` (CGO and a C compiler
> required); `make test-win` = explicit fallback without `-race`;
> `scripts/check.ps1` = `-race` required by default (hard failure without CGO/gcc unless `-AllowNoRace` is passed).

For cross-compiled builds (`linux/arm64`, `darwin/arm64`), the race
detector is not run — only CGO-free **compilability** is
checked by `make build-all`.

## 4. Per-target build procedure

### Linux/amd64 (primary target)

```bash
make build              # standard
make build-pgo          # with PGO profile
```

### Linux/arm64 (cross)

```bash
GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -o build/fibcalc-linux-arm64 ./cmd/fibcalc
```

### macOS/arm64 (Apple Silicon, cross)

```bash
GOOS=darwin GOARCH=arm64 CGO_ENABLED=0 go build -o build/fibcalc-darwin-arm64 ./cmd/fibcalc
```

### Windows/amd64

```bash
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -o build/fibcalc.exe ./cmd/fibcalc
```

### Reproducible container

```bash
docker build -t fibcalc:local .
docker run --rm fibcalc:local --help
```

The distroless image ships only the statically linked binary (no libc
runtime, no shell). To debug: replace the final stage with
`gcr.io/distroless/base-debian12:debug`.

## 5. Local verification

`make build-all` runs `go build` for the following targets and must
pass without error before any commit touching `internal/bigfft/` or
`internal/fibonacci/`:

- `linux/amd64`
- `linux/arm64`
- `windows/amd64`
- `windows/arm64`
- `darwin/amd64`
- `darwin/arm64`

A regression introducing an amd64-only dependency not guarded by
`//go:build` will immediately fail one of the targets above.

Verified on 2026-09-04 from a Windows host, by replaying the six `go build`
commands that `build-all` issues (`GOOS=<os> GOARCH=<arch> go build -trimpath ./cmd/fibcalc`):
all six targets exit 0.

## 6. Known limitations

- **No cross-arch bench**: the figures in
  `docs/audits/bench-baseline.txt` come from an amd64 host. An
  arm64 benchmark needs an Apple Silicon or ARM Linux workstation.
- **GMP not tested when cross-compiling**: the `gmp` tag requires CGO, so no
  cross target exercises it. The automated local check is step `3b` of
  `scripts/check.sh`, which triggers when `gmp.h` is found under `/usr/include`,
  `/usr/include/x86_64-linux-gnu`, `/usr/include/aarch64-linux-gnu`,
  `/opt/homebrew/include`, or `/usr/local/include` (hard failure when present,
  SKIP otherwise; verified green under WSL2 with `libgmp-dev`), complemented by
  the CI `cpu-gmp` job on `ubuntu-latest`. `check.ps1` has no equivalent of this step.
- **WebAssembly**: not supported, but **not** because of the compute core.
  Verified on 2026-08-09, re-verified on 2026-09-04 (`go1.27.0`, same results):
  the compute core compiles for both WASM targets —
  `GOOS=js GOARCH=wasm go build ./internal/bigfft/ ./internal/fibonacci/... ./internal/progress/`
  **passes**, and so does the same command under `GOOS=wasip1 GOARCH=wasm` — even
  though these packages are precisely
  the ones that import `runtime/debug` (`import` blocks of `internal/bigfft/fft.go`
  and of `internal/fibonacci/memory/gc_control.go`) and that carry the
  post-condition panic assertions. What breaks is the third-party TUI stack:
  `GOOS=js GOARCH=wasm go build ./...` fails in
  `github.com/charmbracelet/bubbletea` (`p.listenForResize undefined`,
  `undefined: openInputTTY`, …) and `GOOS=wasip1 GOARCH=wasm go build ./...`
  fails in `github.com/muesli/termenv` (`output.ColorProfile undefined`, …).
  A WASM port would therefore go through excluding `internal/tui` and its
  dependencies, not through rewriting the core.
- **`unsafe`**: **`0` production imports across all OS/arch targets**, enforced
  by the AST guard `TestRepoInvariants/NoUnsafeImports` in
  `internal/invariants_test.go`. Specifically: `internal/bigfft/fft.go` uses
  `bits.UintSize`, `internal/bigfft/fft_cache.go` encodes words via a
  stack-allocated `binary.LittleEndian.PutUint64` buffer, `internal/bigfft`
  `internal/bigfft` vector arithmetic and NTT/Garner kernels use
  `arith_{amd64,arm64}.s` / `ntt_kernels_{amd64,arm64}.s` / `arith_purego.go`
  (no `go:linkname`, `0 zmm`), `internal/bigfft/ntt_*.go` and `internal/fibc/*.go`
  use zero `unsafe`, and `internal/clock/clock_windows.go` uses typed
  `windows.GetSystemTimePreciseAsFileTime(&ft)`. The only `unsafe` imports in
  the module live in two arena-aliasing unit tests
  (`internal/fibonacci/memory/arena_test.go`,
  `internal/fibonacci/state_pool_arena_test.go`).
- **32-bit**: compiles since 2026-09-07, not tested by CI and not distributed; see §1.

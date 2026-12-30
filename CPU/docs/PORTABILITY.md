# Portability — FibCalc

Reference document for the supported OS/arch matrix, pure-Go and assembly fallbacks, and per-target builds.

## 1. Supported Matrix

| OS | Architecture | CGO / `-race` | Kernels | Verification |
|---|---|---|---|---|
| Linux | `amd64` | Yes (`gcc`) | `arith_amd64.s` (11) + `ntt_amd64.s` (20) | `scripts/check.sh` (`-race`, `0 zmm`) |
| Windows | `amd64` | Yes (`gcc`/`clang`) | `arith_amd64.s` (11) + `ntt_amd64.s` (20) | `scripts/check.ps1` (`-race`, `0 zmm`) |
| Linux | `arm64` | Cross-compiled | `arith_arm64.s` (10) + `ntt_arm64.s` (20) | `GOOS=linux GOARCH=arm64 go build/vet ./...` |
| Windows | `arm64` | Cross-compiled | `arith_arm64.s` (10) + `ntt_arm64.s` (20) | `GOOS=windows GOARCH=arm64 go build/vet ./...` |
| macOS | `arm64` | Cross-compiled | `arith_arm64.s` (10) + `ntt_arm64.s` (20) | `GOOS=darwin GOARCH=arm64 go build/vet ./...` |
| Linux | `386` (32-bit) | Cross-compiled | Pure-Go `math/bits` (`arith_ref.go`, `ntt_ref.go`) | `GOOS=linux GOARCH=386 go build/vet ./...` |

## 2. Unified `[]uint64` Representation & Platform Fallbacks

### 2.1 `internal/arith` Assembly & Pure Go

- Every integer value is represented as little-endian **`[]uint64`** (`limbBits = 64`), even on 32-bit targets (`GOARCH=386`), removing the former `ntt_words_{64,32}.go` and `limbs_{64,32}.go` adapters with **zero `unsafe`** and **zero `//go:linkname`**.
- **Pure-Go always compiled**: `arith_ref.go` and `ntt_ref.go` carry no build tags and run on all non-`amd64`/non-`arm64` architectures, under `-tags purego`, or when `EngineConfig.ForcePureGo == true`.
- **`amd64 && !purego`**: `kernels_amd64.go` probes `golang.org/x/sys/cpu` (`cpu.X86.HasBMI2 && cpu.X86.HasADX`) inside `NewEngine` to enable `addMulVVWBMI2` and the 20 BMI2/ADX NTT/Garner kernels (`0` AVX-512 `zmm`, enforced by `ZeroAVX512ZMM`).
- **`arm64 && !purego`**: `kernels_arm64.go` binds the 10 ARMv8 arithmetic kernels (`arith_arm64.s`, preserving `R18`/`R28`) and 20 ARMv8 NTT/Garner kernels (`ntt_arm64.s`).

### 2.2 `internal/cli` Clock & OS Preflight

- **High-resolution clock**: `clock_windows.go` (`//go:build windows`) uses typed `golang.org/x/sys/windows.GetSystemTimePreciseAsFileTime` (`0 unsafe`); `clock_other.go` (`//go:build !windows`) wraps `time.Now()`.
- **OS memory/disk preflight**: `preflight_windows.go`, `preflight_linux.go`, `preflight_darwin.go`, and `preflight_other.go` read OS limits without `gopsutil` and without `unsafe` (Windows lazy CIM probe when `Estimate.TotalBytes >= 4 GiB`; `syscall.Statfs` / Windows `GetDiskFreeSpaceEx` via `x/sys/windows`). Failed OS probes never block valid calculations.

### 2.3 32-bit Addressing Bounds

On 32-bit targets (`bits.UintSize == 32`), `fib.AddressableHeapBytes` caps addressable memory at `4 GiB`, `largeWordPoolEnabled` is disabled (`> 16M` limbs), and `ArenaSizingForN` guards against `math.MaxInt` overflow.

## 3. Race Detector

Both `scripts/check.sh` and `scripts/check.ps1` run `go test -race -shuffle=on -count=1 ./...` by default (`-AllowNoRace` is an explicit opt-out on Windows hosts lacking `gcc`/`clang`).

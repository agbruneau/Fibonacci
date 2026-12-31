# Portability — FibCalc

Reference document for the supported OS/architecture matrix, pure-Go and assembly fallbacks, OS-specific clock/preflight adapters, 32-bit addressing bounds, and binary endianness portability.

## 1. Supported Matrix

| OS | Architecture | CGO / `-race` | Kernels | Verification |
|---|---|---|---|---|
| Linux | `amd64` | Yes (`gcc`) | `arith_amd64.s` (11) + `ntt_amd64.s` (20) | [`scripts/check.sh`](../scripts/check.sh) (`-race`, `0 zmm`) |
| Windows | `amd64` | Yes (`gcc`/`clang`) | `arith_amd64.s` (11) + `ntt_amd64.s` (20) | [`scripts/check.ps1`](../scripts/check.ps1) (`-race`, `0 zmm`) |
| macOS | `amd64` | Cross-compiled | `arith_amd64.s` (11) + `ntt_amd64.s` (20) | `GOOS=darwin GOARCH=amd64 go build ./cmd/fibcalc` (`make build-darwin`) |
| Linux | `arm64` | Cross-compiled *(local-only gates; historical `ubuntu-24.04-arm` run in [ADR-0018](adr/0018-ntt-asm-amd64-arm64.md))* | `arith_arm64.s` (10) + `ntt_arm64.s` (20) | `GOOS=linux GOARCH=arm64 go build/vet ./...` |
| Windows | `arm64` | Cross-compiled | `arith_arm64.s` (10) + `ntt_arm64.s` (20) | `GOOS=windows GOARCH=arm64 go build/vet ./...` |
| macOS | `arm64` | Cross-compiled | `arith_arm64.s` (10) + `ntt_arm64.s` (20) | `GOOS=darwin GOARCH=arm64 go build/vet ./...` |
| Linux | `386` (32-bit) | Cross-compiled | Pure-Go `math/bits` (`arith_ref.go`, `ntt_ref.go`) | `GOOS=linux GOARCH=386 go build/vet ./...` |

## 2. Unified `[]uint64` Representation & Platform Fallbacks

### 2.1 `internal/arith` Assembly & Pure Go

- Every integer value is represented as little-endian **`[]uint64`** (`limbBits = 64`), even on 32-bit targets (`GOARCH=386`), removing all `big.Word` width adapters with **zero `unsafe`** and **zero `//go:linkname`**.
- **Pure-Go always compiled**: `arith_ref.go` (10 arithmetic kernels) and `ntt_ref.go` (20 NTT/Garner kernels) carry no build tags and run automatically on all non-`amd64`/non-`arm64` architectures, when built with `-tags purego` (`kernels_purego.go`), or when `EngineConfig.ForcePureGo == true`.
- **`amd64 && !purego`** (`kernels_amd64.go`): `NewEngine` probes `golang.org/x/sys/cpu` (`cpu.X86.HasBMI2 && cpu.X86.HasADX`) per instance to select `addMulVVWBMI2` (8× `MULXQ`/`ADCXQ`/`ADOXQ`) and the 20 BMI2/ADX NTT/Garner kernels, falling back cleanly to baseline `addMulVVW` and pure-Go `ntt_*Ref` on older x86-64 CPUs without `SIGILL`. Zero AVX-512 `zmm` instructions are emitted across module symbols (enforced by `ZeroAVX512ZMM` and `scripts/check.{sh,ps1}`).
- **`arm64 && !purego`** (`kernels_arm64.go`): binds the 10 baseline ARMv8 multi-word kernels (`arith_arm64.s`, preserving platform register `R18` and goroutine register `R28`) and 20 baseline ARMv8 NTT/Garner kernels (`ntt_arm64.s`) requiring no optional ARM extensions.

### 2.2 `internal/cli` OS-Specific Clock & Preflight

All OS adapters avoid `gopsutil` and contain **zero `unsafe` imports**:

| File | Build Tag | Implementation |
|---|---|---|
| `clock_windows.go` | `windows` | Typed `golang.org/x/sys/windows.GetSystemTimePreciseAsFileTime` (`100 ns` ticks via `bits.Mul64`/`Div64`), avoiding Windows's coarse `~0.5 ms` `time.Now()` tick |
| `clock_other.go` | `!windows` | Wraps `time.Now()` / `time.Since` (clamped at `>= 0`) |
| `preflight_windows.go` | `windows` | Reads Go `debug.SetMemoryLimit(-1)` first; when `estTotalBytes >= 4 GiB`, runs a 2s-timeout PowerShell `Get-CimInstance Win32_OperatingSystem` probe and returns `min(goLimit, avail)`; disk free space via typed `windows.GetDiskFreeSpaceEx`; volume match via `filepath.VolumeName` |
| `preflight_linux.go` | `linux` | Reads `MemAvailable` (fallback `MemTotal`) from `/proc/meminfo` via `os.OpenRoot("/proc")`; disk free space via `golang.org/x/sys/unix.Statfs`; volume match via `unix.Stat` (`Dev`) |
| `preflight_darwin.go` | `darwin` | Reads `hw.memsize` via `golang.org/x/sys/unix.SysctlUint64`; disk free space via `golang.org/x/sys/unix.Statfs`; volume match via `unix.Stat` (`Dev`) |
| `preflight_other.go` | `!windows && !linux && !darwin` | Safe no-op (`0, nil` RAM/disk; lexical `dirA == dirB` volume match) |

Failed OS probes never block valid calculations: an unavailable probe yields `0, nil` and falls back cleanly to explicit `-memory-limit` or runtime execution.

### 2.3 32-bit Addressing Bounds

- **`fib.AddressableHeapBytes`**: `1 << (32 + (bits.UintSize-32)/2)` — `4 GiB` (`2^32`) on 32-bit targets and `256 TiB` (`2^48`) on 64-bit targets (`internal/fib/budget.go`). Requests exceeding `AddressableHeapBytes` fail closed with `exit 4` (`IndexTooLargeError` / `MemoryError{Unaddressable: true}`).
- **Pool & arena guards**: `largeWordPoolEnabled = bits.UintSize == 64` disables `> 16 Mi`-limb `largeWordPools` on 32-bit (`internal/arith/pools.go`), and `ArenaSizingForN` clamps against `MaxReasonableLimbs = 1 << (bits.UintSize - 4)` (`internal/fib/arena.go`) to prevent `int` overflow.
- **Unified FFT threshold**: Because `limbBits = 64` everywhere, `DefaultFFTThreshold` is `220,000` bits on both 32-bit and 64-bit targets.

## 3. Endianness, Binary Formats & Filesystem Portability

- **Architecture- and endianness-independent binary streams (`internal/fibc`)**: Every `"FIBC"` v1 and `"LUCC"` v1 header (`24` bytes) and `[]uint64` limb payload is encoded/decoded explicitly through `encoding/binary.LittleEndian` (`PutUint32`, `PutUint64`, `Uint32`, `Uint64`) with **zero `unsafe`** type punning. Consequently, `.fibc`, `.lucc`, `BoundarySHA256`, Merkle RFC 6962 roots, and `TitanCert v1/v1.1/v1.2` JSON files are **bit-identical** across little-endian and big-endian hosts, 32-bit and 64-bit CPUs, and `CPU/` ↔ `GPU/` (`FibTitan`).
- **Path confinement & atomic writes**: File reads in `internal/fibc` (`ComputeFileMerkleRoot`) and `internal/cert` (`VerifyFile`, `LoadAndVerifyFile`, Ed25519 key loading) use Go's `os.OpenRoot` to confine access to the target directory. Output writes (`internal/cli/atomicfile.go`) create a sibling temp file, `Chmod(0o600)`, `Sync()`, `Close()`, and `os.Rename()` (cleaning up the temp file on failure).
- **Ed25519 private-key permissions (`internal/cert/ed25519.go`)**: On POSIX hosts (`runtime.GOOS != "windows"`), `LoadEd25519PrivateKeyFile` rejects private keys with group/world permission bits (`mode & 0o077 != 0`, `ErrInsecureKeyPermissions`). On Windows, POSIX permission bits are not enforced because ACLs govern file access.

## 4. Race Detector

Both [`scripts/check.sh`](../scripts/check.sh) and [`scripts/check.ps1`](../scripts/check.ps1) run `go test -race -shuffle=on -count=1 ./...` by default (`-AllowNoRace` is an explicit opt-out on Windows hosts lacking `gcc`/`clang`). Build details: [`BUILD.md`](BUILD.md).

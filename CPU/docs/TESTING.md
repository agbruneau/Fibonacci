# Testing Strategy

## Overview

FibCalc uses a layered verification suite covering unit tests, golden vectors, property-based tests (`pgregory.net/rapid`), **10 fuzz targets**, architectural & invariant gates (`internal/arch_test.go`, `internal/invariants_test.go`), end-to-end tests (`test/e2e/e2e_test.go`), and cross-binary differential tests (`test/e2e/diff_test.go`).

## Quick Reference Commands

```bash
go test -v -race -shuffle=on -count=1 ./...       # Full suite with race detector
go test -tags purego -race -shuffle=on ./...       # Pure-Go fallback verification
make fuzz-smoke                                    # 30s mutation run across all 10 fuzz targets
powershell -NoProfile -File scripts\check.ps1      # Windows full quality gate
bash scripts/check.sh                              # Linux/macOS/WSL full quality gate
```

## Coverage

Both `scripts/check.ps1` and `scripts/check.sh` enforce a **hard `>= 90.0%` global statement coverage floor** (`make coverage-check` runs `--coverage-only`). During J7 qualification (`2026-12-30`, `go1.27.5`), total statement coverage measured **`91.1%`**.

## Golden File Tests

- **Golden vectors**: `internal/fib/testdata/fibonacci_golden.json` (26 entries up to `F(200,000)`, `SHA-256 = bee18603850052592ca36842ed75c60dd6651023335f1833ec26a395de616d5c`).
- **Independent oracle**: `cmd/generate-golden/main.go` uses iterative `math/big` with zero internal package imports (`os.OpenRoot` atomic write) so golden regeneration never becomes circular.

## Fuzz Testing (10 Targets)

| Fuzz Target | Package | Scope |
|---|---|---|
| `FuzzMul` | `internal/arith` | Tier 1/2/3 `Engine.Mul` parity vs `math/big` |
| `FuzzSqr` | `internal/arith` | Tier 1/2/3 `Engine.Sqr` parity vs `math/big` |
| `FuzzNTTMulSqr` | `internal/arith` | 3-prime 64-bit 5-smooth `SqrNTT` & `MulNTTFinal` (Direct & Compact) vs `math/big` |
| `FuzzFastDoublingConsistency` | `internal/fib` | Cross-validates `fast` vs `matrix` up to `N = 200,000` |
| `FuzzMatrixConsistency` | `internal/fib` | Validates `matrix` (`fib`/`lucas`/`pair`) vs identities and `fast` |
| `FuzzFibonacciIdentities` | `internal/fib` | Doubling, d'Ocagne, Cassini, and addition identities |
| `FuzzProgressMonotonicity` | `internal/fib` | Monotonicity and `[0.0, 1.0]` bounds of progress callbacks |
| `FuzzInspectStream` | `internal/fibc` | Untrusted `"FIBC"` / `"LUCC"` / mixed-pair streams & Merkle inspection |
| `FuzzDecodeJSON` | `internal/cert` | Strict `TitanCert` JSON decoding (unknown/cross-version keys, trailing tokens, byte caps) |
| `FuzzParseListSpec` | `internal/cli` | List/range parser edge cases and overflow safety |

## Architecture-Layering Gate (`internal/arch_test.go`)

`TestArchitectureLayering` runs `go list` across `github.com/agbruneau/Fib/CPU/...` and checks `allowedImports` bijectively:
- Exactly **9 packages** (`7` production + `2` test) and **7 internal import edges**.
- `TestCheckArchitectureGraphRejectsViolations` verifies rejection of unclassified packages, forbidden edges, dead edges, and missing packages.

## Repository Invariants Gate (`internal/invariants_test.go`)

`TestRepoInvariants` enforces 11 autonomous invariants (each backed by a negative witness in `TestInvariantCheckersRejectViolations`) plus `TestMarkdownLinksValid`:
1. `EncodingAndLF`: UTF-8 without BOM and LF (`\n`) only on all text files.
2. `PowerShell51Rules`: strict PowerShell 5.1 syntax in `*.ps1` (no `??`, `??=`, `?.`, `&&`, `||`, `-Parallel`).
3. `NoUnsafeImports`: zero `"unsafe"` imports across production and tests.
4. `NoLinkname`: zero `//go:linkname` directives.
5. `NoNolintOrNosec`: zero `//nolint` or `#nosec` comments across production and tests.
6. `NoBusinessInitAndGlobalSync`: zero business `func init()`, zero global `sync.*`/`atomic.*`/`chan` outside the 2-site allowlist (`gcGlobalMu` in `internal/fib`, `getBinetConstants` in `internal/cert`).
7. `NoReadMemStats`: zero `runtime.ReadMemStats` in production (`runtime/metrics` only).
8. `NoBase10OnBigResults`: `math/big` prohibited in `internal/{arith,fib,cli}` and `cmd/fibcalc`; no `.Text(10)`/`.Append(..., 10)` outside `internal/fibc/sci_fallback.go` and `cmd/generate-golden`.
9. `DockerfileMakefileLdflagsParity`: exact parity of `-X main.{Version,Commit,BuildDate}`, `-pgo=auto`, and `-trimpath`.
10. `ZeroAVX512ZMM`: zero `zmm`/`Z0..31` instructions across `>= 20` module symbols via `go tool objdump -gnu` + double negative witness (`PROTO-04` + stdlib `AVX512|avx512|ieeeCLMUL`).
11. `DependencyCeiling`: `go.mod` pinned to `go 1.26.1` without `toolchain`, limited to `x/sync`, `x/sys`, `rapid`.
12. `TestMarkdownLinksValid`: zero broken relative Markdown links or `#anchor` slugs across all `*.md` files (with a single legacy archive allowlist entry for `docs/adr/0015-perf-audit-2026-12-decisions.md`).

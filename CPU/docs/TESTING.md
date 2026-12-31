# Testing Strategy

## Overview

FibCalc uses a layered verification strategy covering unit tests, golden binary vectors, **6 property-based tests** (`pgregory.net/rapid`), ASM-vs-PureGo kernel parity and allocation-budget checks, **10 fuzz targets** (`testing.F`), architectural & invariant gates ([`internal/arch_test.go`](../internal/arch_test.go), [`internal/invariants_test.go`](../internal/invariants_test.go)), end-to-end and differential binary suites ([`test/e2e/e2e_test.go`](../test/e2e/e2e_test.go), [`test/e2e/diff_test.go`](../test/e2e/diff_test.go)), and monorepo formal verification (`formal/` Z3 SMT + TLA+ TLC).

## Quick Reference Commands

```bash
go test -v -race -shuffle=on -count=1 ./...       # Full suite with race detector
go test -tags purego -race -shuffle=on ./...       # Pure-Go fallback verification
make test-win                                      # No-CGO / no-race run (POSIX/WSL)
make fuzz-smoke                                    # 30s mutation run across all 10 fuzz targets
make coverage-check                                # Hard >= 90.0% coverage floor (--coverage-only)
bash scripts/check.sh                              # Linux/macOS/WSL full 8-step quality gate
```

```powershell
powershell -NoProfile -File scripts\check.ps1                  # Windows full 8-step quality gate (-race)
powershell -NoProfile -File scripts\check.ps1 -CoverageOnly    # Coverage floor check only
powershell -NoProfile -File scripts\check.ps1 -AllowNoRace     # Opt-out on Windows hosts without gcc/clang
```

## Coverage

Both [`scripts/check.ps1`](../scripts/check.ps1) and [`scripts/check.sh`](../scripts/check.sh) enforce a **hard `>= 90.0%` global statement coverage floor** (`make coverage-check` runs `scripts/check.sh --coverage-only`; Windows supports `scripts\check.ps1 -CoverageOnly`). During J7 qualification (`2026-12-30`, `go1.27.5`, `-race`), total statement coverage measured **`91.1%`** (`90.9%` non-race on Windows 11).

## Golden File Tests

- **Golden corpus**: `internal/fib/testdata/fibonacci_golden.json` (**26 entries** covering `N = 0` through `F(200,000)`, file `SHA-256 = bee18603850052592ca36842ed75c60dd6651023335f1833ec26a395de616d5c`).
- **Verification (`internal/fib/golden_test.go`)**: `TestGoldenCorpusAndCrossAlgoParity` validates both `fast` and `matrix` across `fib`, `lucas`, and `pair`, checks exact `"FIBC"` v1 frame `SHA-256` digests, and enforces the exact Pell identity $L(N)^2 - 5F(N)^2 = 4(-1)^N$ on every entry.
- **Independent oracle ([`cmd/generate-golden/main.go`](../cmd/generate-golden/main.go))**: Uses iterative `math/big` with **zero internal imports** and writes via `os.OpenRoot` directory confinement (`os.O_RDWR|os.O_CREATE|os.O_TRUNC`, `0o600`), preventing circular golden generation.

## Property-Based Tests (`pgregory.net/rapid`, 6 Suites)

Six `rapid.Check` property tests validate algebraic identities and stateful streaming invariants under randomized inputs:

| Test Function | Package / File | Properties Verified |
|---|---|---|
| `TestCassini_Rapid` | `internal/fib/property_test.go` | Cassini's identity $F(n-1)F(n+1) - F(n)^2 = (-1)^n$ across `fast` and `matrix` (`n in [1, 25,000]`) |
| `TestDOcagne_Rapid` | `internal/fib/property_test.go` | d'Ocagne's identity $\|F(m)F(n+1) - F(m+1)F(n)\| = F(n-m)$ |
| `TestAddition_Rapid` | `internal/fib/property_test.go` | Addition formula $F(m+n) = F(m)F(n+1) + F(m-1)F(n)$ |
| `TestPell_Rapid` | `internal/fib/property_test.go` | Lucas-Pell identity $L(n)^2 - 5F(n)^2 = 4(-1)^n$ in `pair` mode |
| `TestFastMatrixParity_Rapid` | `internal/fib/property_test.go` | Exact `fast` vs `matrix` parity on `(F(n), L(n))` and recurrence $F(n) = F(n-1) + F(n-2)$ |
| `TestMerkleBuilderRapid` | `internal/fibc/merkle_rapid_test.go` | Stateful `MerkleBuilder` machine (`Write`, `Sum` purity/idempotence, streaming vs one-shot parity, RFC 6962 oracle, tampered/truncated proof rejection, CVE-2012-2459 immunity) |

## ASM Parity, Concurrency & Allocation-Budget Tests

- **`TestArithKernelsParity`** (`internal/arith/kernels_test.go`): Compares native assembly (`ForcePureGo: false`) against pure-Go reference (`ForcePureGo: true`) and `math/big` across all 10 arithmetic operations (including adversarial all-ones dual `CF+OF` chains for `addMulVVWBMI2` and aliased `addSubVV` slices).
- **`TestNTTKernelsParity20`** (`internal/arith/ntt_kernels_test.go`): Verifies exact parity across all **20** NTT & 192-bit Garner kernels (`pointwiseSqr`/`Mul`, `difSmall4`/`ditSmall4`, `difRadix4`/`ditRadix4`, `garnerStage1`, `garnerCarry1`) and validates CRT congruences mod $P_1, P_2, P_3$ against `math/big`.
- **NTT allocation budget (`internal/arith/ntt_test.go`)**: Enforces `< 100 allocs/op` on `32K_words` for `SqrNTT`, `MulNTTFinal` Direct, and `MulNTTFinal` Compact.
- **GC & arena safety (`internal/fib/arena_gc_test.go`)**: Verifies 3-index non-aliasing `Arena` slicing, `MaxPooledBitLen` release order, `GCController` mode/user-`GOMEMLIMIT` preservation, and 8-worker concurrent panic-safe `WithGC` restoration.

## Fuzz Testing (10 Targets)

Executed as seed replay on every `go test ./...` and as 30s mutation runs via `make fuzz-smoke`:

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

## End-to-End & Cross-Binary Differential Suites (`test/e2e/`)

- **[`test/e2e/e2e_test.go`](../test/e2e/e2e_test.go)**: Builds the real `./cmd/fibcalc` binary once in `TestMain` (skipped under `-short`) and tests `--version` (5 lines), `--help`, exit codes (`0/1/2/3/4/130`), removed-flag rejection (`exit 4`), `-machine` structured errors, `-progress-stderr`, `-list`/`-range`, `"FIBC"`/`"LUCC"`/`pair` binary emission, `TitanCert v1.1/v1.2` signing/verification (`VERIFIED_END_TO_END` vs `CERT_CONSISTENT_NOT_E2E_PROOF`), and `-compare-cert`.
- **[`test/e2e/diff_test.go`](../test/e2e/diff_test.go)**: Activated when `FIBCALC_REF_BIN` points to a reference binary (skipped otherwise); validates the `13 × 3 × 3` matrix (`117` cases across `{fib, lucas, pair}` × `{fast, matrix, all}`), scientific precision `{1, 7, 17, 34}`, streaming lists/ranges, and bidirectional `TitanCert` cross-verification.

## Architecture-Layering Gate ([`internal/arch_test.go`](../internal/arch_test.go))

`TestArchitectureLayering` runs `go list` across `github.com/agbruneau/Fib/CPU/...` and checks `allowedImports` bijectively:
- Exactly **9 packages** (`7` production + `2` test) and **7 direct internal imports**.
- `TestCheckArchitectureGraphRejectsViolations` runs `1` nominal + `4` negative checks verifying rejection of unclassified packages, forbidden edges, dead edges, and missing packages.

## Repository Invariants Gate ([`internal/invariants_test.go`](../internal/invariants_test.go))

`TestRepoInvariants` enforces **11** autonomous subtests, accompanied by the top-level **`TestMarkdownLinksValid`** check; all **12** checkers are backed by in-memory negative witnesses in `TestInvariantCheckersRejectViolations`:

1. `EncodingAndLF`: UTF-8 without BOM and LF (`\n`) only on all text files.
2. `PowerShell51Rules`: strict PowerShell 5.1 syntax in `*.ps1` (no `??`, `??=`, `?.`, `&&`, `||`, `-Parallel`).
3. `NoUnsafeImports`: zero `"unsafe"` imports across production and tests.
4. `NoLinkname`: zero `//go:linkname` directives in `.go` and `.s`.
5. `NoNolintOrNosec`: zero `//nolint` or `#nosec` comments across production, tests, and `.s`.
6. `NoBusinessInitAndGlobalSync`: zero business `func init()`, zero global `sync.*`/`atomic.*`/`chan` outside the 2-site allowlist (`gcGlobalMu` in `internal/fib`, `getBinetConstants` in `internal/cert`).
7. `NoReadMemStats`: zero `runtime.ReadMemStats` in production (`runtime/metrics` only).
8. `NoBase10OnBigResults`: `math/big` prohibited in `internal/{arith,fib,cli}` and `cmd/fibcalc`, unexported-only in `internal/fibc/sci_fallback.go`; no `.Text(10)`/`.Append(..., 10)` outside `internal/fibc/sci_fallback.go` and `cmd/generate-golden`.
9. `DockerfileMakefileLdflagsParity`: exact parity of `-X main.{Version,Commit,BuildDate}`, `-pgo=auto`, and `-trimpath` between [`Makefile`](../Makefile) and [`Dockerfile`](../Dockerfile).
10. `ZeroAVX512ZMM`: zero `zmm`/`Z0..31` instructions across `>= 20` module symbols via `go tool objdump -gnu` + double negative witness (`PROTO-04` + stdlib `AVX512|avx512|ieeeCLMUL`).
11. `DependencyCeiling`: [`go.mod`](../go.mod) pinned to `go 1.26.1` without `toolchain`, limited to `x/sync`, `x/sys`, `rapid`.

**Top-level Markdown check**: `TestMarkdownLinksValid` enforces zero broken relative Markdown links, zero links escaping the `CPU/` module root, and zero broken GFM `#anchor` slugs across all `CPU/**/*.md` files (with a single legacy allowlist entry for `docs/adr/0015-perf-audit-2026-12-decisions.md` -> `../../internal/audit_ids_test.go`).

## Monorepo Formal Verification (`formal/`)

Beyond Go unit and fuzz tests, core `CPU/` arithmetic and concurrency invariants are formally verified from the monorepo root (`formal/scripts/verify-formal.ps1` / `verify-formal.sh`, `< 60 s`, `0 CU`):

- **Z3 SMT (`QF_BV`, `Z3 5.4.1`, 42 `unsat` checks)**:
  - `formal/smt/gen_smt.go --check` verifies AST and constant hashes against `formal/smt/ast_lock.json` across **8 `CPU/` Go files**, **31 constants**, and **18 functions**.
  - `formal/smt/ntt_arith.smt2` (`22 unsat`): modular constants, `nttAddMod`, `nttSubMod`, `nttReduceWord`, Goldilocks `P1`, Solinas `P2`, and Montgomery `P3` arithmetic.
  - `formal/smt/garner_192.smt2` (`11 unsat`): 192-bit CRT `garnerStage1X2Ref`, `garnerCarryPass1ChunkWithCarryRef`, and `propagateCarryRange`.
  - `formal/smt/oracle_bitlen.smt2` (`4 unsat`): 128-bit `ExactBitlen` and `ExactBitlenLucas` bounds and monotonicity across `[0, 2.5e18]`.
  - `formal/smt/memory_sat.smt2` (`5 unsat`): saturating `uint64`/`int64` arithmetic in `budget.go` and `gc_control.go`.
  - Combined with `TestArithKernelsParity` and `TestNTTKernelsParity20`, this forms a composed proof chain extending from pure-Go reference code to the 61 assembly kernels.
- **TLA+ Model Checking (`TLC 1.8.0`, no `-deadlock`)**:
  - `formal/tla/GCController.tla` (`GCController.cfg`): exhaustively checks `GCController` safety (`DepthMatchesActive`, `GCDisabledWhileActive`, `RestoredWhenIdle`, `UserLimitPreserved`, `SafeLimitMonotonic`) and liveness (`EventuallyRestored`, `AggressiveTriggersDeferredGC`), paired with negative counterexample `GCController_SharedBug.cfg` proving `RestoredWhenIdle` fails in 4 steps if a single instance is shared across goroutines.
- **Formal state-machine & parity slice**: `verify-formal.{ps1,sh}` also executes `go test -C CPU -race -count=1 ./internal/fibc ./internal/fib ./internal/arith -run 'Rapid|Property|TestGCController|TestNTTKernelsParity20|TestArithKernelsParity'`.

# Architecture Validation Report — FibCalc (`CPU/`)

**Module**: `FibCalc` (`github.com/agbruneau/Fib/CPU`, `go 1.26.1`, `3` direct dependencies: `golang.org/x/sync`, `golang.org/x/sys`, test-only `pgregory.net/rapid`)

This document records the bijective dependency graph, autonomous AST/binary invariants, and reproducible quality gates enforced automatically at test time.

## 1) Layer Bijection & DAG Orientation (`9` Packages / `7` Direct Internal Imports)

The module contains exactly **`9` packages** (`7` production + `2` test) and **`7` direct internal imports**, enforced bijectively by [`internal/arch_test.go`](../../../internal/arch_test.go) (`TestArchitectureLayering` + `TestCheckArchitectureGraphRejectsViolations` with `1` nominal and `4` negative witnesses: unclassified package, forbidden edge, dead edge, missing package):

| Package | Permitted Direct Internal Imports | Architectural Role |
|---|---|---|
| `cmd/fibcalc` | `internal/cli` | CLI binary entrypoint + `default.pgo` (`1` edge) |
| `cmd/generate-golden` | *(none)* | Standalone iterative `math/big` oracle for `26` golden vectors (`0` edges) |
| `internal/cli` | `internal/arith`, `internal/cert`, `internal/fib`, `internal/fibc` | CLI parsing (`37` flags, `21` `FIBCALC_*`), OS preflight, atomic I/O (`4` edges) |
| `internal/fib` | `internal/arith` | `Runner`, Takahashi `fast`, `signedNat` `matrix`, streaming, `Arena`, `GCController` (`1` edge) |
| `internal/cert` | `internal/fibc` | Oracle witnesses, Binet `832b`, `TitanCert v1/v1.1/v1.2`, Ed25519 (`1` edge) |
| `internal/arith` | *(none — pure leaf)* | `Nat` (`[]uint64`), `Engine`, `31` `amd64` / `30` `arm64` ASM + pure-Go kernels (`0` edges) |
| `internal/fibc` | *(none — pure leaf)* | `"FIBC"`/`"LUCC"` v1 codecs, boundary digests, Merkle RFC 6962, `sci61` (`0` edges) |
| `internal` | *(none — test package)* | Autonomous architecture and repo invariant gates (`arch_test.go`, `invariants_test.go`) |
| `test/e2e` | *(none — test package)* | Black-box compiled-binary E2E and cross-binary differential (`FIBCALC_REF_BIN`) suite |

## 2) Autonomous Invariants (`11 + 1` Checks & `12/12` Negative Witnesses)

[`internal/invariants_test.go`](../../../internal/invariants_test.go) executes `TestRepoInvariants` (**`11` subtests**), `TestMarkdownLinksValid` (**`12`th top-level check**), and `TestInvariantCheckersRejectViolations` (**`12/12` negative witnesses** covering every invariant plus Markdown link validation):

1. `EncodingAndLF` — valid UTF-8, zero BOM, strict LF (`\n`) across Go, ASM, Markdown, scripts, and build files.
2. `PowerShell51Rules` — bans PS 7+ operators (`??`, `??=`, `?.`, `&&`, `||`, `-Parallel`) in `.ps1` scripts.
3. `NoUnsafeImports` — `0 unsafe` across both production and test Go files.
4. `NoLinkname` — `0 //go:linkname` across `.go` and `.s` files.
5. `NoNolintOrNosec` — `0 //nolint` and `0 #nosec` across production, tests, and assembly.
6. `NoBusinessInitAndGlobalSync` — `0` production `func init()` and `0` global `sync`/`atomic`/`chan` state outside the strict 2-site allowlist (`gcGlobalMu` in `internal/fib`, `getBinetConstants` in `internal/cert`).
7. `NoReadMemStats` — `0 runtime.ReadMemStats` in production (`runtime/metrics` only).
8. `NoBase10OnBigResults` — forbids `math/big` in `arith`, `fib`, `cli`, `cmd/fibcalc`; restricts `math/big` in `fibc` to private `sci_fallback.go` and forbids `.Text(10)`/`.Append(..., 10)` outside `sci_fallback.go` and `cmd/generate-golden`.
9. `DockerfileMakefileLdflagsParity` — verifies `-pgo=auto`, `-trimpath`, and exact `-X main.{BuildDate,Commit,Version}` parity.
10. `ZeroAVX512ZMM` — disassembles `./cmd/fibcalc` via `go tool objdump -gnu` (`>= 20` module symbols, `0` AVX-512 `zmm` instructions, verified by synthetic `PROTO-04` and stdlib witnesses).
11. `DependencyCeiling` — enforces `module github.com/agbruneau/Fib/CPU`, `go 1.26.1`, zero `toolchain` directive, zero banned deps (`charmbracelet`, `gopsutil`, `gmp`), and the 3-dependency ceiling.
12. `TestMarkdownLinksValid` — validates all internal Markdown relative paths and GFM `#anchor` slugs inside `CPU/` (rejecting repo-root escapes).

## 3) Quality Gates, Fuzzing, Golden Vectors & Formal Proofs

- **Pre-commit gates ([`scripts/check.sh`](../../../scripts/check.sh), [`scripts/check.ps1`](../../../scripts/check.ps1), [`scripts/tools.env`](../../../scripts/tools.env))**: `go build ./...`, `ZeroAVX512ZMM`, `go vet ./...`, `go test -race -shuffle=on -count=1`, `golangci-lint@v2.15.0`, `gosec@v2.30.0 -tags purego ./...`, coverage floor **`>= 90.0%`**, and `govulncheck@v1.7.0 ./...`.
- **Property, parity, golden & fuzz coverage**: `6` `rapid` property suites (`pgregory.net/rapid`), ASM/pure-Go parity suites (`TestArithKernelsParity`, `TestNTTKernelsParity20`), **`26` binary golden vectors** (`internal/fib/testdata/fibonacci_golden.json`), and **`10` fuzz targets** (`arith`: `3`, `fib`: `4`, `fibc`: `1`, `cert`: `1`, `cli`: `1`). See [`TESTING.md`](../../TESTING.md).
- **Monorepo-level formal proofs & doc gates** *(executed from monorepo root)*: `formal/smt/` (Z3 `QF_BV`, `42` `unsat` proofs + `ast_lock.json`), `formal/tla/GCController.tla` (TLA+ TLC), `scripts/verify_docs.go` (`7/7`), and `scripts/verify_invariants.go`.

## 4) Re-Verifying Locally

```sh
go list -f '{{.ImportPath}}{{range .Imports}} {{.}}{{end}}' github.com/agbruneau/Fib/CPU/...
go test -count=1 ./internal -run '^(TestArchitectureLayering|TestCheckArchitectureGraphRejectsViolations|TestRepoInvariants|TestInvariantCheckersRejectViolations|TestMarkdownLinksValid)$'
bash scripts/check.sh
```

On native Windows PowerShell 5.1+:

```powershell
powershell -NoProfile -File scripts\check.ps1
```

---
[← Back to the architecture hub](../README.md) · Narrative legend: [`ARCH.md` §9](../../ARCH.md#9-testing--quality-gates).

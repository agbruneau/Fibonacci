# Architecture Validation

**Project**: FibCalc (`github.com/agbruneau/Fib/CPU`)

This document records the bijective dependency graph and architectural invariants enforced automatically at test time.

## Layer Tightness & Dependency Direction

The module contains **9 packages** (`7` production + `2` test) and **7 direct internal import edges** enforced by [`internal/arch_test.go`](../../../internal/arch_test.go):

| Package | Permitted Direct Internal Imports |
|---|---|
| `cmd/fibcalc` | `internal/cli` |
| `cmd/generate-golden` | *(none — standalone `math/big` oracle)* |
| `internal` | *(none — `arch_test.go`, `invariants_test.go`)* |
| `internal/arith` | *(none — pure leaf)* |
| `internal/fibc` | *(none — pure leaf)* |
| `internal/cert` | `internal/fibc` |
| `internal/fib` | `internal/arith` |
| `internal/cli` | `internal/arith`, `internal/cert`, `internal/fib`, `internal/fibc` |
| `test/e2e` | *(none — external black-box & differential suite)* |

### Re-Verifying the Graph

```sh
go list -f '{{.ImportPath}}{{range .Imports}} {{.}}{{end}}' github.com/agbruneau/Fib/CPU/...
```

Every `go test ./...` run executes `TestArchitectureLayering` and `TestRepoInvariants` (`11/11` invariants + `11/11` negative witnesses + `TestMarkdownLinksValid`).

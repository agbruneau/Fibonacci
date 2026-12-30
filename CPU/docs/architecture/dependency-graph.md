# Internal Dependency Graph

The module's **7 direct internal imports** across **9 packages** (`7` production + `2` test), enforced bijectively by [`internal/arch_test.go`](../../internal/arch_test.go) (`TestArchitectureLayering`).

```mermaid
flowchart LR
    subgraph Entry["Entry Points & Test Suites"]
        main["cmd/fibcalc"]
        gen["cmd/generate-golden<br/>(0 internal imports)"]
        internal_test["internal (arch_test, invariants_test)"]
        e2e["test/e2e"]
    end

    subgraph App["CLI & Attestation"]
        cli["internal/cli"]
        cert["internal/cert"]
    end

    subgraph Compute["Sequence Engine"]
        fib["internal/fib"]
    end

    subgraph Leaves["Pure Leaves (0 internal imports)"]
        arith["internal/arith"]
        fibc["internal/fibc"]
    end

    main --> cli
    cli --> arith
    cli --> cert
    cli --> fib
    cli --> fibc
    fib --> arith
    cert --> fibc
```

---
[← Back to the architecture hub](./README.md) · Narrative legend: [`ARCH.md` §2](../ARCH.md#2-high-level-architecture-clean-architecture) and [§3](../ARCH.md#3-directory-structure).

# FibCalc (`CPU/`) Architecture — Detailed Reference

This directory holds the detailed architecture documentation of FibCalc (`7` production packages, `2` test packages, **`7` direct internal import edges**). See [`docs/ARCH.md`](../ARCH.md) for the narrative legend and [`docs/adr/`](../adr/) for Architectural Decision Records (`0000`–`0019`).

## 1) Architecture Diagrams (C4 Model)

- **[System Context](system-context.md)**: High-level boundary of FibCalc with the user, OS, and local filesystem. — *legend: [`ARCH.md` §1](../ARCH.md#1-project-overview)*
- **[Container Diagram](container-diagram.md)**: Logical containers corresponding directly to the 7 production packages. — *legend: [`ARCH.md` §2](../ARCH.md#2-high-level-architecture-clean-architecture)*
- **[Component Diagram](component-diagram.md)**: `classDiagram` of `arith.Engine`, `fib.Runner`, `fibc`, `cert`, and `cli`. — *legend: [`ARCH.md` §4](../ARCH.md#4-core-packages-and-key-types)*

## 2) Dependency Graph

- **[Dependency Graph](dependency-graph.md)**: The module's **7 direct internal imports** across **9 packages** (`7` production + `2` test), enforced bijectively by [`internal/arch_test.go`](../../internal/arch_test.go).

## 3) Data Flows and Execution Paths

- **CLI Execution**: [`ARCH.md` §6](../ARCH.md#6-data-flow-cli-input-to-final-result)
- **[Configuration Resolution](flows/config-flow.md)** — *legend: [`ARCH.md` §8](../ARCH.md#8-configuration-and-environment)*
- **[Fast Doubling Pipeline](flows/fastdoubling.md)** — *legend: [`ARCH.md` §7A](../ARCH.md#7a-fast-doubling-runner)*
- **[Matrix Exponentiation Pipeline](flows/matrix.md)** — *legend: [`ARCH.md` §7B](../ARCH.md#7b-matrix-exponentiation-runner)*
- **[Three-Tier Arithmetic Pipeline](flows/fft-pipeline.md)** — *legend: [`ARCH.md` §7C](../ARCH.md#7c-three-tier-arithmetic-engine-internalarith)*

## 4) Design Patterns & Validation

- **[Design Patterns Inventory](patterns/design-patterns.md)** — *legend: [`ARCH.md` §5](../ARCH.md#5-design-patterns)*
- **[Interface & Type Hierarchy](patterns/interface-hierarchy.md)** — *legend: [`ARCH.md` §5](../ARCH.md#5-design-patterns)*
- **[Architecture Validation Report](validation/validation-report.md)** — reproducible `go list` verification and structural invariants.

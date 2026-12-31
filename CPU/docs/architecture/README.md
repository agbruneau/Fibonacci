# FibCalc (`CPU/`) Architecture — Detailed Reference

This directory holds the detailed architecture documentation and visual reference of FibCalc (**`7` production packages**, **`2` test packages**, **`7` direct internal import edges**, and **`10` Mermaid figures**: `9` in this directory plus `1` inline CLI execution flow in [`docs/ARCH.md` §6](../ARCH.md#6-data-flow-cli-input-to-final-result)). See [`docs/ARCH.md`](../ARCH.md) for the narrative legend and [`docs/adr/`](../adr/) for Architectural Decision Records (`0000`–`0019`).

## 1) Architecture Diagrams (C4 Model)

- **[System Context](system-context.md)**: C4 Level 1 boundary of FibCalc with the user, optional black-box CLI orchestrators (`Cockpit/`, `Colab/`), the OS/hardware, and the local filesystem. — *legend: [`ARCH.md` §1](../ARCH.md#1-project-overview)*
- **[Container Diagram](container-diagram.md)**: C4 Level 2 containers corresponding bijectively to the `7` production packages and `7` direct internal imports. — *legend: [`ARCH.md` §2](../ARCH.md#2-high-level-architecture-clean-architecture)*
- **[Component Diagram](component-diagram.md)**: `classDiagram` of primary types and collaborations across `internal/{cli,fib,arith,cert,fibc}`. — *legend: [`ARCH.md` §4](../ARCH.md#4-core-packages-and-key-types)*

## 2) Dependency Graph

- **[Dependency Graph](dependency-graph.md)**: The module's **`7` direct internal imports** across **`9` packages** (`7` production + `2` test), enforced bijectively by [`internal/arch_test.go`](../../internal/arch_test.go). — *legend: [`ARCH.md` §2](../ARCH.md#2-high-level-architecture-clean-architecture) and [§3](../ARCH.md#3-directory-structure)*

## 3) Data Flows and Execution Paths

- **CLI Execution**: inline Mermaid figure in [`ARCH.md` §6](../ARCH.md#6-data-flow-cli-input-to-final-result)
- **[Configuration Resolution](flows/config-flow.md)** — *legend: [`ARCH.md` §8](../ARCH.md#8-configuration-and-environment)*
- **[Fast Doubling Pipeline](flows/fastdoubling.md)** — *legend: [`ARCH.md` §7A](../ARCH.md#7a-fast-doubling-runner)*
- **[Matrix Exponentiation Pipeline](flows/matrix.md)** — *legend: [`ARCH.md` §7B](../ARCH.md#7b-matrix-exponentiation-runner)*
- **[Three-Tier Arithmetic Pipeline](flows/fft-pipeline.md)** — *legend: [`ARCH.md` §7C](../ARCH.md#7c-three-tier-arithmetic-engine-internalarith)*

## 4) Design Patterns & Validation

- **[Design Patterns Inventory](patterns/design-patterns.md)** — *legend: [`ARCH.md` §5](../ARCH.md#5-design-patterns)*
- **[Interface & Type Hierarchy](patterns/interface-hierarchy.md)** — *legend: [`ARCH.md` §5](../ARCH.md#5-design-patterns)*
- **[Architecture Validation Report](validation/validation-report.md)** — reproducible `go list` verification, [`internal/arch_test.go`](../../internal/arch_test.go), and [`internal/invariants_test.go`](../../internal/invariants_test.go).

# Graphe de dépendances internes (`GPU/` FibTitan)

Le module Go compte exactement **11 paquets / 13 arêtes / 4 feuilles pures** (`13 direct internal imports` à travers `11 packages`), verrouillés par bijection stricte dans [`internal/arch_test.go`](../../internal/arch_test.go) (`TestArchitectureLayering`). Les workers natifs C++20/CUDA (qui partagent les `12` en-têtes C++20 de `engines/common/`) sont isolés derrière une frontière de processus IPC JSONL v4 sans CGO, en liste blanche d'exécutables sans shell (`SEC-EXEC-01`).

```mermaid
flowchart LR
    subgraph Entry["Points d'entrée et suites de tests racine"]
        fibtitan["cmd/fibtitan"]
        wasm["cmd/titancert-wasm"]
        internal_test["internal (arch_test, invariants_test)"]
        contracts["contracts (tests E2E jalons M0-M2 + 12 vecteurs dorés)"]
    end

    subgraph App["Orchestration CLI"]
        cli["internal/cli"]
    end

    subgraph Exec["Exécution et transport"]
        fastpath["internal/fastpath"]
        protocol["internal/protocol"]
    end

    subgraph Leaves["4 feuilles pures (0 import interne)"]
        dag["internal/dag"]
        fibc["internal/fibc"]
        oracle["internal/oracle"]
        sysinfo["internal/sysinfo"]
    end

    subgraph Native["Workers natifs hors-processus (0 CGO)"]
        wcpu["engines/cpu (fibtitan-cpu)"]
        wcuda["engines/cuda (fibtitan-cuda)"]
    end

    fibtitan --> cli
    wasm --> fibc
    wasm --> oracle
    cli --> dag
    cli --> fastpath
    cli --> fibc
    cli --> oracle
    cli --> protocol
    cli --> sysinfo
    fastpath --> fibc
    fastpath --> oracle
    protocol --> fibc
    protocol --> oracle
    protocol -.->|"IPC JSONL v4 (sans shell, SEC-EXEC-01)"| wcpu
    protocol -.->|"IPC JSONL v4 (sans shell, SEC-EXEC-01)"| wcuda
```

---
[← Retour au hub d'architecture](./README.md) · Légende narrative : [`ARCH.md` §2](../ARCH.md#2-architecture-de-haut-niveau-clean-architecture) et [§3](../ARCH.md#3-structure-des-répertoires).

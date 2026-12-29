# Internal Dependency Graph

The module's **50 direct internal imports** across **24 packages** (`22` production, including the `internal/fibc` and `internal/oracle` leaves), one per edge — no more, no fewer. Enforced mechanically by `internal/arch_test.go` (`TestArchitectureLayering`) and reproducible via the `go list` pipeline in the [validation record](./validation/validation-report.md#layer-tightness--dependency-direction).

```mermaid
flowchart LR
    subgraph Entry["Entry Point"]
        main["cmd/fibcalc<br/>main.go"]
    end

    subgraph Tooling["Dev Tooling"]
        gen["cmd/generate-golden<br/>golden oracle — zero internal imports"]
    end

    subgraph Core["Application Core"]
        app["internal/app<br/>Lifecycle & Dispatch"]
        config["internal/config<br/>Flag Parsing & Env"]
    end

    subgraph Orchestration["Orchestration Layer"]
        orch["internal/orchestration<br/>Parallel Execution"]
    end

    subgraph Business["Business Logic"]
        fib["internal/fibonacci<br/>Algorithms & Frameworks"]
        bigfft["internal/bigfft<br/>Fermat FFT & NTT 3x64b ASM"]
        calib["internal/calibration<br/>Benchmarking & Tuning"]
        fibmem["internal/fibonacci/memory<br/>Arena, GC, Budget"]
        fibmath["internal/fibonacci/fibmath<br/>Size of F(n): log₂ φ, 93, BitsFor"]
    end

    subgraph Presentation["Presentation Layer"]
        cli["internal/cli<br/>CLI Output"]
        completion["internal/cli/completion<br/>Shell Completion"]
        tui["internal/tui<br/>TUI Dashboard"]
    end

    subgraph Support["Support Packages (Leaf Nodes)"]
        apperrors["internal/apperrors"]
        format["internal/format"]
        metrics["internal/metrics"]
        progress["internal/progress"]
        ui["internal/ui"]
        testutil["internal/testutil"]
        clock["internal/clock<br/>High-resolution timing"]
        fibc["internal/fibc<br/>FIBC v1 / LUCC v1 codec &amp; O(1) sci (256 KiB, 0 unsafe)"]
        oracle["internal/oracle<br/>TitanCert v1/v1.1/v1.2 oracle (0 unsafe)"]
    end

    main --> app
    main --> apperrors
    app --> config
    app --> orch
    app --> cli
    app --> tui
    app --> calib
    app --> fib
    app --> apperrors
    app --> ui

    orch --> fib
    orch --> apperrors
    orch --> progress
    orch --> fibmem
    orch --> clock

    config --> apperrors
    config --> fibmem
    config --> ui

    calib --> fib
    calib --> bigfft
    calib --> config
    calib --> apperrors
    calib --> progress
    calib --> clock

    fib --> bigfft
    fib --> apperrors
    fib --> progress
    fib --> fibmem
    fib --> fibmath
    fibmem --> fibmath

    cli --> format
    cli --> apperrors
    cli --> metrics
    cli --> ui
    cli --> orch
    cli --> config
    cli --> progress
    cli --> calib
    cli --> fibc
    cli --> oracle

    tui --> format
    tui --> metrics
    tui --> ui
    tui --> apperrors
    tui --> config
    tui --> orch
    tui --> progress
    tui --> fibc

    app --> fibmem
    app --> completion

    style Entry fill:#e1f5fe
    style Tooling fill:#ede7f6
    style Core fill:#f3e5f5
    style Orchestration fill:#fff3e0
    style Business fill:#e8f5e9
    style Presentation fill:#fce4ec
    style Support fill:#f5f5f5
```

---
[← Back to the architecture hub](./README.md)
Narrative legend of this figure: [§2 High-Level Architecture](../ARCH.md#2-high-level-architecture-clean-architecture) and [§3 Directory Structure](../ARCH.md#3-directory-structure).

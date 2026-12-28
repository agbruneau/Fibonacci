# Container Diagram — C4 Level 2

Breakdown of the application into logical containers. Every `Rel` between two `Container`s is a direct Go import; `Rel(user, entry, …)` is the only exception (a `Person` → `Container` relation).

```mermaid
C4Container
    title Container Diagram — FibCalc (C4 Level 2)

    Person(user, "User")

    Container_Boundary(fibcalc, "FibCalc Application") {
        Container(entry, "Entry Point", "cmd/fibcalc", "main.go — delegates to app.New() and app.Run()")
        Container(app, "Application Core", "internal/app", "Lifecycle management, mode dispatching")
        Container(config, "Configuration", "internal/config", "Flag parsing, env var overrides, validation")
        Container(orch, "Orchestration", "internal/orchestration", "Parallel execution via errgroup, result analysis")
        Container(fib, "Fibonacci Algorithms", "internal/fibonacci", "Takahashi Fast Doubling (F(N)/L(N)/pair), Matrix (knownFibDet/isFibSymMatrix/Strassen), FFT-based, GMP, streaming lists")
        Container(bigfft, "FFT & NTT Engine", "internal/bigfft", "Recursive Fermat FFT (<=192M words), 3-prime 64-bit 5-smooth 4-step NTT (>192M words) + amd64/arm64 ASM (ADR-0018), LRU cache, O(1) sci")
        Container(cli, "CLI Presentation", "internal/cli", "Spinner, progress bar, ETA, FIBC/LUCC v1 binary (-format bin), TitanCert v1/v1.1/v1.2 (-verify) & O(1) sci formatting, -list/-range")
        Container(tui, "TUI Presentation", "internal/tui", "Bubble Tea Elm architecture, dashboard panels, non-STW runtime/metrics")
        Container(calib, "Calibration", "internal/calibration", "Benchmarking, threshold estimation, v5 profile persistence")
        Container(support, "Leaf Packages", "internal/*", "apperrors, clock, fibc, format, metrics, oracle, progress, ui, testutil, fibonacci/memory, fibonacci/fibmath, cli/completion — every one has zero internal imports except fibonacci/memory, which imports fibonacci/fibmath")
    }

    Rel(user, entry, "Invokes")
    Rel(entry, app, "Delegates to")
    Rel(entry, support, "apperrors — Exit* codes for os.Exit")
    Rel(app, config, "Parses configuration")
    Rel(app, calib, "Loads/runs calibration")
    Rel(app, orch, "Dispatches calculation")
    Rel(app, fib, "Creates calculators via factory")
    Rel(app, cli, "CLI mode presentation")
    Rel(app, tui, "TUI mode presentation")
    Rel(orch, fib, "Runs calculators")
    Rel(fib, bigfft, "Fermat FFT / NTT 3x64b & O(1) sci")
    Rel(cli, orch, "Implements ProgressReporter/ResultPresenter")
    Rel(cli, calib, "Implements CalibrationReporter")
    Rel(cli, config, "Reads AppConfig")
    Rel(tui, orch, "Implements ProgressReporter/ResultPresenter")
    Rel(tui, config, "Reads AppConfig")
    Rel(calib, config, "Reads AppConfig, adaptive estimates")
    Rel(calib, bigfft, "Benchmarks bigfft.Mul")
    Rel(calib, fib, "Benchmarks algorithms")
    Rel(app, support, "apperrors, ui, fibonacci/memory, cli/completion")
    Rel(config, support, "apperrors, ui, fibonacci/memory")
    Rel(orch, support, "apperrors, clock, progress, fibonacci/memory")
    Rel(fib, support, "apperrors, progress, fibonacci/memory, fibonacci/fibmath")
    Rel(cli, support, "apperrors, fibc, format, metrics, oracle, progress, ui")
    Rel(tui, support, "apperrors, format, metrics, progress, ui")
    Rel(calib, support, "apperrors, clock, progress")
```

---
[← Back to the architecture hub](./README.md)
Narrative legend of this figure: [§2 High-Level Architecture](../ARCH.md#2-high-level-architecture-clean-architecture).

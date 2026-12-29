# Interface Hierarchy

The project's key interfaces and their implementations, grouped by domain (computation, observation, allocation).

```mermaid
classDiagram
    direction TB

    %% Source file noted per class (basename only — line numbers omitted
    %% deliberately, they drift on every edit; grep the basename to locate).

    %% ── Computation Interfaces ──

    class Calculator {
        <<interface>>
        calculator.go
        +Calculate(ctx, progressChan, calcIndex, n, opts) *big.Int, error
        +Name() string
    }

    class CoreCalculator {
        <<interface>>
        calculator.go
        +CalculateCore(ctx, reporter, n, opts) *big.Int, error
        +Name() string
    }

    class CalculatorSource {
        <<interface>>
        orchestration/interfaces.go
        +List() []string
        +Get(name) Calculator, error
    }

    class Multiplier {
        <<interface>>
        strategy.go
        +Multiply(z, x, y, opts) *big.Int, error
        +Square(z, x, opts) *big.Int, error
        +Name() string
    }

    class DoublingStepExecutor {
        <<interface>>
        strategy.go
        embeds Multiplier
        +ExecuteStep(ctx, state, opts, inParallel) error
        +ExecuteFinalStep(ctx, state, nOdd, opts, inParallel) error
    }

    %% ── Observation Interfaces ──

    class ProgressObserver {
        <<interface>>
        observer.go
        +Update(calcIndex, progress)
    }

    class ProgressReporter {
        <<interface>>
        interfaces.go
        +DisplayProgress(wg, progressChan, numCalculators, out)
    }

    class ResultPresenter {
        <<interface>>
        interfaces.go
        +PresentComparisonTable(results, out)
        +PresentResult(result, n, verbose, details, showValue, out)
    }

    class ErrorHandler {
        <<interface>>
        interfaces.go
        +HandleError(err, duration, out) int
    }

    %% ── Allocation Interfaces ──

    class tempAllocator {
        <<interface>>
        allocator.go
        -allocFermatTemp(n) fermat, func()
        -allocFermatSlice(count, n) []fermat, []big.Word, func()
    }

    %% ── Interface Segregation ──

    DoublingStepExecutor --|> Multiplier : extends (ISP)

    %% ── Implementations ──

    class FibCalculator {
        calculator.go
    }
    class DefaultFactory {
        registry.go
    }
    class AdaptiveStrategy {
        strategy.go
    }
    class FFTOnlyStrategy {
        strategy.go
    }
    class ChannelObserver {
        observers.go
    }
    class LoggingObserver {
        observers.go
    }
    class NoOpObserver {
        observers.go
    }
    class ProgressReporterFunc {
        interfaces.go
    }
    class TUIProgressReporter {
        bridge.go
    }
    class NullProgressReporter {
        interfaces.go
    }
    class CLIResultPresenter {
        presenter.go
    }
    class TUIResultPresenter {
        bridge.go
    }
    class BumpAllocator {
        bump.go
    }
    class poolAllocator {
        allocator.go
    }

    Calculator <|.. FibCalculator
    FibCalculator o-- CoreCalculator : wraps (Decorator)
    CalculatorSource <|.. DefaultFactory
    DoublingStepExecutor <|.. AdaptiveStrategy
    DoublingStepExecutor <|.. FFTOnlyStrategy
    ProgressObserver <|.. ChannelObserver
    ProgressObserver <|.. LoggingObserver
    ProgressObserver <|.. NoOpObserver
    ProgressReporter <|.. ProgressReporterFunc : adapts cli.DisplayProgress
    ProgressReporter <|.. TUIProgressReporter
    ProgressReporter <|.. NullProgressReporter
    ResultPresenter <|.. CLIResultPresenter
    ResultPresenter <|.. TUIResultPresenter
    ErrorHandler <|.. CLIResultPresenter
    ErrorHandler <|.. TUIResultPresenter
    tempAllocator <|.. BumpAllocator
    tempAllocator <|.. poolAllocator

    note for FibCalculator "*FibCalculator implements Calculator (Calculate, Name) plus CalculateWithObservers. It has no CalculateCore, so it does NOT implement CoreCalculator - it composes one through the private core field (Decorator). AdaptiveStrategy and FFTOnlyStrategy implement DoublingStepExecutor (ExecuteStep, ExecuteFinalStep, ExecuteSequenceFinalStep) for Takahashi 2-squaring doubling and 1-multiply final steps."

    note for ErrorHandler "Third collaboration interface of internal/orchestration, alongside ProgressReporter and ResultPresenter (see orchestration/doc.go). AnalyzeComparisonResults takes it as a parameter next to ResultPresenter. Both presenters satisfy it: the conformance assertions sit on consecutive lines in cli/presenter.go and tui/bridge.go."
```

---
[← Back to the architecture hub](../README.md)
Narrative legend of this figure: [§5 Design Patterns](../../ARCH.md#5-design-patterns) and [§8 Presentation Layer Integration](../../ARCH.md#presentation-layer-integration).

# Component Diagram — Core Types and Collaborations

`classDiagram` view of the primary types across `internal/{arith,fibc,cert,fib,cli}`. Arrows show runtime composition and call dependencies.

```mermaid
classDiagram
    direction LR

    class Engine {
        -cfg EngineConfig
        -workersInUse atomic.Int64
        -arithOps arithKernelTable
        -nttOps nttKernelTable
        -nttPlans *nttPlanCache
        -pools *scratchPools
        +NewEngine(cfg EngineConfig) *Engine
        +Mul(ctx, dst, x, y, opts) Nat, error
        +Sqr(ctx, dst, x, opts) Nat, error
        +MulNTTFinal(ctx, dst, x, y, opts) Nat, error
        +SqrNTT(ctx, dst, x, freeX) Nat, error
        +NewFermatPlan(targetLimbs, bump) *FermatPlan, error
        +AcquireBump(capLimbs) *Bump
        +Close() error
    }

    class Bump {
        -buf []uint64
        -offset int
        +Reset()
        +Cap() int
        +Remaining() int
        +Release()
        +Discard()
    }

    class LocalFFTCache {
        -slots [14]localFFTSlot
        +Get(...) polValues, bool
    }

    class Runner {
        -eng *arith.Engine
        -fastCache atomic.Pointer~fastState~
        -fastPool sync.Pool
        -matrixPool sync.Pool
        +NewRunner(eng *arith.Engine) *Runner
        +Calculate(ctx, n, opts, onProgress) Result, error
        +StreamRange(ctx, start, end, opts, emit) error
        +StreamIndices(ctx, indices, opts, emit) error
    }

    class GCController {
        +WithGC(fn func() error) error
    }

    class TitanCertificate {
        +Version string
        +N uint64
        +Sequence string
        +ComputeSHA256() [32]byte
    }

    class AppConfig {
        +N uint64
        +Algo string
        +Sequence string
        +Format string
        +Validate(algos) error
    }

    Runner --> Engine : owns reference
    Engine --> Bump : acquires/releases
    Engine --> LocalFFTCache : serves views
    Runner --> GCController : wraps large runs
```

---
[← Back to the architecture hub](./README.md) · Narrative legend: [`ARCH.md` §4](../ARCH.md#4-core-packages-and-key-types).

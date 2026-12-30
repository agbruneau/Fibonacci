# Interface and Type Hierarchy

Key public contracts across the 7 production packages (anti-stutter `revive`-clean, zero `math/big` leakage across package boundaries).

```mermaid
classDiagram
    direction TB

    class Engine {
        internal/arith/engine.go
        +Workers() int
        +NTTThresholdLimbs() int
        +Mul(ctx, dst, x, y, opts) Nat, error
        +Sqr(ctx, dst, x, opts) Nat, error
        +MulFFT(ctx, dst, x, y) Nat, error
        +SqrFFT(ctx, dst, x) Nat, error
        +MulNTTFinal(ctx, dst, x, y, opts) Nat, error
        +SqrNTT(ctx, dst, x, freeX) Nat, error
        +Close() error
    }

    class Runner {
        internal/fib/runner.go
        +Engine() *arith.Engine
        +Calculate(ctx, n, opts, onProgress) Result, error
        +StreamRange(ctx, start, end, opts, emit) error
        +StreamIndices(ctx, indices, opts, emit) error
    }

    class ProgressFunc {
        <<function type>>
        internal/fib/types.go
        +invoke(progress float64)
    }

    class StreamEmitFunc {
        <<function type>>
        internal/fib/stream.go
        +invoke(idx uint64, fibLimbs, lucasLimbs arith.Nat) error
    }

    class TitanCertificate {
        internal/cert/schema.go
        +ComputeSHA256() [32]byte
        +MarshalJSON() []byte, error
    }

    Runner --> Engine : uses
    Runner --> ProgressFunc : reports via
    Runner --> StreamEmitFunc : streams via
```

---
[← Back to the architecture hub](../README.md) · Narrative legend: [`ARCH.md` §5](../../ARCH.md#5-design-patterns)

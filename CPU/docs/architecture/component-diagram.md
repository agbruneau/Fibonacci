# Component Diagram — Core Types and Collaborations

`classDiagram` view of the primary types and package facades across all five production internal packages (`internal/{cli,fib,arith,cert,fibc}`). Arrows reflect real runtime composition and call dependencies aligned with the 7-edge DAG.

```mermaid
classDiagram
    direction LR

    class CLIEntry {
        <<package internal/cli>>
        +Main(args, info) int
        +Run(ctx, args, info, stdout, stderr) int
        +ParseConfig(name, args, errW, algos) AppConfig, error
        +ApplyAdaptiveThresholds(cfg) AppConfig
    }

    class AppConfig {
        +N uint64
        +Algo string
        +Sequence string
        +Format string
        +MemoryLimitBytes uint64
        +Validate(availableAlgos) error
    }

    class Runner {
        -eng *arith.Engine
        -fastCache atomic.Pointer~fastState~
        -fastPool sync.Pool
        -matrixPool sync.Pool
        +NewRunner(eng) *Runner
        +Calculate(ctx, n, opts, onProgress) Result, error
        +StreamRange(ctx, start, end, opts, emit) error
        +StreamIndices(ctx, indices, opts, emit) error
    }

    class Arena {
        -buf []uint64
        -offset int
        +NewArena(n) *Arena
        +Alloc(limbs) Nat
        +Reset()
        +CapacityLimbs() int
    }

    class GCController {
        -mode GCMode
        -n uint64
        -active bool
        -begun atomic.Bool
        +NewGCController(mode, n, logger) *GCController
        +WithGC(fn) error
    }

    class Engine {
        -cfg EngineConfig
        -workersInUse atomic.Int64
        -closed atomic.Bool
        -arithOps arithKernelTable
        -nttOps nttKernelTable
        -nttPlans *nttPlanCache
        -pools *scratchPools
        +NewEngine(cfg) *Engine
        +Mul(ctx, dst, x, y, opts) Nat, error
        +Sqr(ctx, dst, x, opts) Nat, error
        +MulNTTFinal(ctx, dst, x, y, freeX, freeY, compact) Nat, error
        +SqrNTT(ctx, dst, x, freeX) Nat, error
        +NewFermatPlan(targetLimbs) FermatPlan, error
        +AcquireBump(capLimbs) *Bump
        +Close() error
    }

    class FermatPlan {
        -eng *Engine
        -k int
        -m int
        -n int
        +Forward(ctx, x, bump) *PolValues, error
        +SqrInverseInPlace(ctx, dst, pv, bump) Nat, error
        +MulInverse(ctx, dst, a, b, bump) Nat, error
        +MulInverseInPlace(ctx, dst, a, b, bump) Nat, error
    }

    class Bump {
        -buffer []uint64
        -offset int
        +Reset()
        +Cap() int
        +Remaining() int
        +Release()
        +Discard()
    }

    class LocalFFTCache {
        -plan FermatPlan
        -bump *Bump
        -inline [14]localFFTEntry
        -overflow []localFFTEntry
        +Get(ctx, x) *PolValues, error
        +Release()
    }

    class CertService {
        <<package internal/cert>>
        +Build(cfg) *TitanCertificate, error
        +Verify(c, opts) error
        +VerifyFile(cfg) *VerifyResult, error
        +LoadAndVerifyFile(path, pubkey, reqSig) *TitanCertificate, error
        +Compare(a, b) *CompareReport, error
        +CompareResult(vr, ext) *CompareReport, error
        +ComputeSHA256(c) string, error
        +Seal(c) error
    }

    class TitanCertificate {
        +CertVersion string
        +N uint64
        +Sequence string
        +CertSHA256 string
        +MarshalJSON() []byte, error
    }

    class FIBCCodec {
        <<package internal/fibc>>
        +WriteLimbs(w, n, limbs) error
        +WriteLucasLimbs(w, n, limbs) error
        +InspectMixedFrameStreamWithMerkle(r, primes, chunk, onFrame) int, error
        +ReduceModPrimes(limbs, primes) []uint64, error
        +FormatScientific61(bitlen, top, exact, p) string, error
    }

    class StreamWriter {
        +WriteLimbs(n, limbs) error
        +WriteLucasLimbs(n, limbs) error
        +Flush() error
    }

    class MerkleBuilder {
        +Write(p) int, error
        +Sum() [32]byte, uint64, error
    }

    CLIEntry --> AppConfig : parses & validates
    CLIEntry --> Engine : constructs & closes
    CLIEntry --> Runner : executes calc & streams
    CLIEntry --> CertService : invokes Build / VerifyFile / LoadAndVerifyFile / CompareResult
    CLIEntry --> StreamWriter : streams binary -list/-range
    CLIEntry --> FIBCCodec : formats sci & frames
    Runner --> Engine : owns reference
    Runner --> Arena : carves 5 interior slots
    Runner --> GCController : wraps large runs
    Runner --> LocalFFTCache : caches matrix multiply FFTs
    Engine --> FermatPlan : creates per-step plan
    Engine --> Bump : acquires & releases
    LocalFFTCache --> FermatPlan : computes forward PolValues
    LocalFFTCache --> Bump : borrows transform scratch
    CertService --> TitanCertificate : builds, seals & verifies
    CertService --> FIBCCodec : streams, hashes & reduces
    CertService --> MerkleBuilder : computes RFC 6962 roots
```

---
[← Back to the architecture hub](./README.md) · Narrative legend: [`ARCH.md` §4](../ARCH.md#4-core-packages-and-key-types).

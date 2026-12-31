# Interface and Type Hierarchy

Public structs, function-type callbacks, Go interfaces (`cli.ErrorCoder`, `io.Writer`), error contracts, and storage boundaries across the 7 production packages (anti-stutter `revive`-clean, zero `math/big` leakage across package boundaries).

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
        +MulNTTFinal(ctx, dst, x, y, freeX, freeY, compact) Nat, error
        +SqrNTT(ctx, dst, x, freeX) Nat, error
        +NewFermatPlan(targetLimbs) FermatPlan, error
        +AcquireBump(capLimbs) *Bump
        +Close() error
    }

    class FermatPlan {
        internal/arith/fft_plan.go
        +Forward(ctx, x, bump) *PolValues, error
        +SqrInverseInPlace(ctx, dst, pv, bump) Nat, error
        +MulInverse(ctx, dst, a, b, bump) Nat, error
        +MulInverseInPlace(ctx, dst, a, b, bump) Nat, error
    }

    class Bump {
        internal/arith/bump.go
        +Reset()
        +Cap() int
        +Remaining() int
        +Release()
        +Discard()
    }

    class ArithSentinels {
        <<error sentinels>>
        internal/arith/errors.go
        +ErrEngineClosed
        +ErrInvalidFFTParams
        +ErrShapeMismatch
        +ErrNTTLimitExceeded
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

    class EmitFunc {
        <<function type>>
        internal/fib/types.go
        +invoke(n uint64, fib, lucas arith.Nat) error
    }

    class Arena {
        internal/fib/arena.go
        +Alloc(limbs) Nat
        +Reset()
        +UsedLimbs() int
        +CapacityLimbs() int
    }

    class FibErrors {
        <<error types>>
        internal/fib/types.go
        +InvalidOptionError
        +MemoryError
    }

    class ErrorCoder {
        <<interface>>
        internal/cli/errors.go
        +ErrorCode() string
    }

    class CLIErrorTypes {
        internal/cli/errors.go
        +ConfigError
        +MemoryLimitParseError
        +IndexTooLargeError
        +DiskSpaceError
    }

    class CalculationError {
        internal/cli/errors.go
        +Cause error
        +Unwrap() error
        +FormatDiagnostic() string
    }

    class StreamWriter {
        internal/fibc/format.go
        +WriteLimbs(n, limbs) error
        +WriteLucasLimbs(n, limbs) error
        +Flush() error
    }

    class MerkleBuilder {
        <<io.Writer>>
        internal/fibc/merkle.go
        +Write(p []byte) int, error
        +Sum() [32]byte, uint64, error
    }

    class TitanCertificate {
        internal/cert/schema.go
        +CertVersion string
        +N uint64
        +Sequence string
        +MarshalJSON() []byte, error
    }

    class CertAPI {
        <<package internal/cert>>
        +Build(cfg) *TitanCertificate, error
        +Verify(c, opts) error
        +VerifyFile(cfg) *VerifyResult, error
        +LoadAndVerifyFile(path, pubkey, reqSig) *TitanCertificate, error
        +Compare(a, b) *CompareReport, error
        +CompareResult(vr, ext) *CompareReport, error
        +ComputeSHA256(c) string, error
    }

    Runner --> Engine : delegates arithmetic
    Runner --> ProgressFunc : reports via
    Runner --> EmitFunc : streams via
    Runner --> Arena : carves interior slots
    Runner ..> FibErrors : returns
    Engine --> FermatPlan : creates
    Engine --> Bump : pools
    Engine ..> ArithSentinels : returns
    CLIErrorTypes ..|> ErrorCoder : implements
    CalculationError ..> ErrorCoder : unwrapped by ErrorCodeFor
    CLIErrorTypes ..> FibErrors : mapped alongside via ErrorCodeFor
    CertAPI --> TitanCertificate : seals & verifies
    CertAPI --> MerkleBuilder : hashes RFC 6962 chunks
    CertAPI ..> StreamWriter : wire-compatible FIBC/LUCC v1
```

## Error & Storage Boundaries Summary

| Package | Public Interfaces / Callbacks | Error Sentinels & Typed Errors | Storage / Streaming Primitives |
|---|---|---|---|
| `internal/arith` | `FreeX` / `FreeY func()` (`MulOpts`, `MulNTTFinal`, `SqrNTT`) | `ErrEngineClosed`, `ErrInvalidFFTParams`, `ErrShapeMismatch`, `ErrNTTLimitExceeded` | `Nat` (`[]uint64`), `Bump`, `FermatPlan`, `PolValues`, `LocalFFTCache` |
| `internal/fib` | `ProgressFunc`, `EmitFunc` | `InvalidOptionError`, `MemoryError` | `Arena`, `Result`, `MemoryEstimate`, `GCController` |
| `internal/fibc` | `MerkleBuilder` (`io.Writer`), `onFrame` stream callbacks | `ErrInvalidFormat`, `ErrTrailingBytes`, `ErrReadIO`, `ErrInvalidMerkleChunk`, `ErrInvalidMerkleProof`, `ErrInvalidPrecision`, `ErrInvalidTopLimbs` | `Header`, `StreamWriter`, `FrameSummary`, `LucasFrameSummary`, `MixedFrame`, `MerkleProof` |
| `internal/cert` | `BuildConfig.BinOut` (`io.Writer`) | `ErrInvalidEd25519Key`, `ErrInsecureKeyPermissions`, `ErrEd25519SignatureInvalid`, `ErrEd25519SignatureRequired` | `TitanCertificate` (`v1`/`v1.1`/`v1.2`), `VerifyResult`, `CompareReport` |
| `internal/cli` | `ErrorCoder` (`ErrorCode() string`), `flag.Value` (`strictUint64Value`) | `ErrorCoder` types (`ConfigError`, `MemoryLimitParseError`, `IndexTooLargeError`, `DiskSpaceError`), wrapper `CalculationError` (`Unwrap()` for `ErrorCodeFor`); 8 `ErrCode*`, 6 POSIX exit codes | `writeAtomicFile` (`0600` temp + `fsync` + `rename`), `createScopedFile` (`os.OpenRoot`) |

---
[← Back to the architecture hub](../README.md) · Narrative legend: [`ARCH.md` §5](../../ARCH.md#5-design-patterns).

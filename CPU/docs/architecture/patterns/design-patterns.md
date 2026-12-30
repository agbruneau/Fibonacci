# Design Patterns — FibCalc (`CPU/`)

Authoritative inventory of architectural patterns and mechanisms in the rewritten `[]uint64` codebase ([ADR-0019](../../adr/0019-native-uint64-stateless-rewrite.md)).

## Patterns in Use

| Pattern | Rationale | Implementation Site |
|---|---|---|
| **Instance-Owned Resource Container** | Eliminates global pools, caches, semaphores, and `init()` side effects | `*arith.Engine` (`internal/arith/engine.go`), `*fib.Runner` (`internal/fib/runner.go`) |
| **Three-Tier Strategy Dispatch** | Selects Schoolbook/Karatsuba, Fermat FFT, or 3-prime NTT dynamically by operand size and memory mode | `Engine.Mul`/`Sqr` (`internal/arith/engine.go`, `fft.go`, `ntt_3p64.go`) |
| **Pre-Resolved Kernel Dispatch Table** | Resolves `amd64` BMI2/ADX, `arm64`, or pure-Go kernels once per `Engine` without global atomics | `arithKernelTable`, `nttKernelTable` (`internal/arith/kernels_*.go`) |
| **Scoped Bump Allocator** | $O(1)$ temporary Fermat scratch with 3-index `[lo:hi:hi]` slicing and clean `Discard()` before NTT | `arith.Bump` (`internal/arith/bump.go`) |
| **Interior Calculation Arena** | `~2.66×` contiguous `[]uint64` workspace for interior Takahashi steps, dropped before giant NTT final steps | `fib.Arena` (`internal/fib/arena.go`) |
| **Stack-Bounded Local Transform Cache** | Shares forward Fermat transforms within one matrix multiply/square with `readOnly` slice protection | `arith.LocalFFTCache` (`internal/arith/fft_poly.go`) |
| **Bounded LRU Plan Cache** | Caches twiddle/root plans (`18` entries / `64 MiB` max) scoped to `*arith.Engine` | `nttPlanCache` (`internal/arith/ntt_plan.go`) |
| **Lock-Free Worker Budget** | Prevents deadlocks under nested `Parallel2` / `Parallel3` / `ParallelFor` via CAS on `workersInUse` | `Engine.TryAcquireWorker` (`internal/arith/engine.go`) |
| **Monotone GC Controller** | Suspends GC cleanly (`gc = 0` through `10B`) via `runtime/metrics`, preserving explicit user `GOMEMLIMIT` | `fib.GCController` (`internal/fib/gc_control.go`) |
| **Piecewise Memory Circuit Breaker** | Rejects unaddressable/over-budget indices pre-flight and triggers Compact NTT below `48 GiB` | `fib.EstimateMemory`, `fib.CanCalculate` (`internal/fib/budget.go`) |
| **Fail-Closed Cryptographic Sealing & Atomic Commit** | Verifies all witnesses before writing any byte to `BinOut`; commits `-o` and `-cert-out` via `writeAtomicFile` with rollback | `cert.Build` (`internal/cert/build.go`), `cli.writeAtomicFile` (`internal/cli/atomicfile.go`) |
| **Single-Pass Streaming Inspection** | Validates `"FIBC"`/`"LUCC"` frames, boundary digests, RFC 6962 Merkle, and Montgomery residues in $O(1)$ RAM | `fibc.InspectStream`, `cert.VerifyFile` (`internal/fibc/`, `internal/cert/verify.go`) |

---
[← Back to the architecture hub](../README.md) · Narrative legend: [`ARCH.md` §5](../../ARCH.md#5-design-patterns)

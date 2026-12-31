# Hiérarchie des interfaces et contrats publics (`GPU/`)

Contrats structurants entre la couche CLI, les 4 feuilles pures Go, le module WebAssembly `titancert-wasm` et le moteur natif C++20/CUDA.

```mermaid
classDiagram
    direction TB

    class CLIRunner {
        internal/cli/run.go
        +Run(ctx, args, stdout, stderr) int
        +ParseArgs(args) *Command, error
        +ParseIndex(raw) uint64, error
    }

    class SysinfoPlanner {
        internal/sysinfo/plan.go
        +ShouldUseInproc(engine, maxN, leafLimbs) bool
        +Probe(ctx, spillDir, workerDir) *HostInfo, error
        +PlanExecution(opts, host) *ExecutionPlan, error
        +SolveOptimalToomChain(req) ToomPlan, error
    }

    class ProtocolIPC {
        internal/protocol/protocol.go
        +RunWorkerProcess(ctx, cfg) *SessionResult, error
        +InitMessage
        +CommitItemMessage
        +ChallengeItemMessage
        +ProofItemMessage
        +DoneMessage
    }

    class NativeLeafMulHook {
        <<C++20 callback>>
        engines/common/ntt_15smooth_3p64.hpp
        +invoke(a, na, b, nb, out, nout, is_square) void
    }

    class OracleContracts {
        internal/oracle/oracle.go
        +ExactBitlen(n) uint64
        +ExactBitlenLucas(n) uint64
        +DrawChallengePrimes(r, count) []uint64, error
        +VerifyCertJSON(raw, opts) *TitanCertificate, error
        +CompareCerts(left, right) []CertDiff, error
    }

    class WASMExports {
        cmd/titancert-wasm/verifier.go
        +VerifyCertJSON(jsonStr, pubkeyHex, requireEd25519) CertVerifyResult
        +CompareCertsJSON(leftJSON, rightJSON) CompareCertsResult
        +VerifyMerkleInclusionJSON(proofJSON) MerkleInclusionResult
        +NewFrameVerifier(chunkBytes, challengeCount, pubkeyHex) *FrameVerifier
    }

    CLIRunner --> SysinfoPlanner : planifie R0..R3
    CLIRunner --> ProtocolIPC : pilote R2 / R3
    CLIRunner --> OracleContracts : vérifie & scelle
    ProtocolIPC ..> NativeLeafMulHook : pilote subprocess JSONL v4
    WASMExports --> OracleContracts : réutilise 0-dep en navigateur
```

---
[← Retour au hub d'architecture](../README.md) · Légende narrative : [`ARCH.md` §5](../../ARCH.md#5-patrons-de-conception).

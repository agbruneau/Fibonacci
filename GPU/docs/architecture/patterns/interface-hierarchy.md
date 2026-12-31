# Hiérarchie des interfaces et contrats publics (`GPU/`)

Contrats structurants entre la couche CLI, les 4 feuilles pures Go (`internal/dag`, `internal/fibc`, `internal/oracle`, `internal/sysinfo`), la couche IPC `internal/protocol`, le module WebAssembly `titancert-wasm` et le moteur natif C++20/CUDA.

```mermaid
classDiagram
    direction TB

    class CLIRunner {
        <<package internal/cli>>
        +Run(ctx, args, stdout, stderr) int
        +ParseArgs(args) *Command, error
        +ParseIndex(raw) uint64, error
    }

    class SysinfoPlanner {
        <<package internal/sysinfo>>
        +ShouldUseInproc(engine, maxN, leafLimbs) bool
        +Probe(ctx, spillDir, workerDir) *HostInfo, error
        +PlanExecution(opts, host) *ExecutionPlan, error
        +SolveOptimalToomChain(req) ToomPlan, error
    }

    class DAGPlanner {
        <<package internal/dag>>
        +BuildPlan(targets) *Plan, error
        +Plan
        +Node
    }

    class FIBCContracts {
        <<package internal/fibc>>
        +WriteFrame(w, n, bitlen, limbs) string, error
        +WriteLucasFrame(w, n, bitlen, limbs) string, error
        +InspectMixedFrameStream(r, primes, onFrame) int, error
        +VerifyMerkleInclusion(chunkData, proof, expectedRoot) error
        +FormatScientific61(bitlen, topLimbs, exactIn, precision) string, error
    }

    class ProtocolIPC {
        <<package internal/protocol>>
        +RunWorkerProcess(ctx, cfg) *SessionResult, error
        +RunSessionStreams(ctx, w, r, cfg) *SessionResult, error
        +InitMessage
        +ProgressMessage
        +CommitItemMessage
        +ChallengeItemMessage
        +ProofItemMessage
        +DoneMessage
        +ErrorMessage
    }

    class NativeLeafMulHook {
        <<C++20 callback>>
        engines/common/ntt_15smooth_3p64.hpp
        +invoke(a, na, b, nb, out, nout, is_square) void
    }

    class OracleContracts {
        <<package internal/oracle>>
        +ExactBitlen(n) uint64
        +ExactBitlenLucas(n) uint64
        +DrawChallengePrimes(count) []uint64, error
        +DrawChallengePrimesFrom(rng, count) []uint64, error
        +VerifyCertJSON(raw, opts) *TitanCertificate, error
        +CompareCerts(a, b) *CompareReport, error
    }

    class WASMExports {
        <<package cmd/titancert-wasm>>
        +VerifyCertJSON(jsonStr, pubkeyHex, requireEd25519) CertVerifyResult
        +CompareCertsJSON(aStr, bStr) CompareCertsResult
        +VerifyMerkleInclusionJSON(chunkData, proofJSON, expectedRootHex) MerkleInclusionResult
        +NewFrameVerifier(expectedKind, merkleChunkBytes, expectedRootHex) *FrameVerifier, error
    }

    CLIRunner --> SysinfoPlanner : planifie R0..R3
    CLIRunner --> DAGPlanner : planifie list
    CLIRunner --> ProtocolIPC : pilote R2 / R3
    CLIRunner --> FIBCContracts : encode et inspecte
    CLIRunner --> OracleContracts : vérifie et scelle
    ProtocolIPC --> FIBCContracts : valide trames .tmp
    ProtocolIPC --> OracleContracts : tire et vérifie défis
    ProtocolIPC ..> NativeLeafMulHook : pilote subprocess JSONL v4
    WASMExports --> FIBCContracts : streaming et Merkle RFC 6962
    WASMExports --> OracleContracts : réutilise 0-dep en navigateur
```

---
[← Retour au hub d'architecture](../README.md) · Légende narrative : [`ARCH.md` §5](../../ARCH.md#5-patrons-de-conception).

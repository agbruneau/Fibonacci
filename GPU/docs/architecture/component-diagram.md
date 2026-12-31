# Diagramme de composants — Types principaux et collaborations (`GPU/`)

Vue `classDiagram` des structures principales (`Command`, `HostInfo`, `ExecutionPlan`, `Plan`, `SessionConfig`, `TitanCertificate`, `FrameVerifier`) et façades fonctionnelles de paquet (`Fastpath`, `FIBCCodec`) de l'orchestrateur Go et du vérificateur WebAssembly (`internal/{cli,sysinfo,protocol,fastpath,dag,fibc,oracle}` et `cmd/titancert-wasm`).

```mermaid
classDiagram
    direction LR

    class Command {
        <<internal/cli>>
        +Subcommand string
        +Sequence string
        +Targets []uint64
        +Engine string
        +Format string
        +Compact string
        +ParseArgs(args) *Command, error
    }

    class HostInfo {
        <<internal/sysinfo>>
        +CPUCores int
        +RAMAvailBytes uint64
        +DiskUsableBytes uint64
        +DiskProfile string
        +IOBackendMode string
        +HasGPU bool
        +GPUVRAMTotalBytes uint64
        +Probe(ctx, spillDir, workerDir) *HostInfo, error
    }

    class ExecutionPlan {
        <<internal/sysinfo>>
        +Regime string
        +Engine string
        +LeafLimbs uint64
        +LeafNTTLen uint64
        +ToomChain []int
        +CompactRoot int
        +PeakRAMBytes uint64
        +PeakDiskBytes uint64
        +PlanExecution(opts, host) *ExecutionPlan, error
    }

    class Plan {
        <<internal/dag>>
        +Targets []uint64
        +TargetNodeIDs []int
        +Nodes []Node
        +PeakLiveNodes int
        +BuildPlan(targets) *Plan, error
    }

    class Fastpath {
        <<package internal/fastpath>>
        +ComputeSingle(ctx, n, opts) *Result, error
        +ComputeDAG(ctx, plan, opts) []*Result, error
        +EstimateR1RAMBytes(n) uint64
    }

    class SessionConfig {
        <<internal/protocol>>
        +WorkerBinaryPath string
        +Init InitMessage
        +ChallengePrimes int
        +FinalOutputPath string
        +RunWorkerProcess(ctx, cfg) *SessionResult, error
        +RunSessionStreams(ctx, w, r, cfg) *SessionResult, error
    }

    class FIBCCodec {
        <<package internal/fibc>>
        +WriteFrame(w, n, bitlen, limbs) string, error
        +WriteLucasFrame(w, n, bitlen, limbs) string, error
        +InspectMixedFrameStream(r, primes, onFrame) int, error
        +FormatScientific61(bitlen, topLimbs, exactIn, precision) string, error
        +VerifyMerkleInclusion(chunkData, proof, expectedRoot) error
    }

    class TitanCertificate {
        <<internal/oracle>>
        +CertVersion string
        +N uint64
        +Sequence string
        +ComputeCertSHA256(c) string, error
        +VerifyCertJSON(raw, opts) *TitanCertificate, error
        +CompareCerts(a, b) *CompareReport, error
    }

    class FrameVerifier {
        <<cmd/titancert-wasm>>
        +NewFrameVerifier(expectedKind, merkleChunkBytes, expectedRootHex) *FrameVerifier, error
        +PushChunk(chunk []byte) error
        +Finish(challengePrimes int) FrameVerifyResult
        +VerifyCertJSON(jsonStr, pubkeyHex, requireEd25519) CertVerifyResult
        +CompareCertsJSON(aStr, bStr) CompareCertsResult
        +VerifyMerkleInclusionJSON(chunkData, proofJSON, expectedRootHex) MerkleInclusionResult
    }

    Command --> ExecutionPlan : paramètre PlanOptions
    HostInfo --> ExecutionPlan : alimente budgets RAM/VRAM/NVMe
    Command --> Plan : construit pour list
    Command --> Fastpath : délègue R0 / R1
    Command --> SessionConfig : délègue R2 / R3
    Fastpath --> FIBCCodec : encode et sci61
    Fastpath --> TitanCertificate : scelle preuve
    SessionConfig --> FIBCCodec : vérifie trames/Merkle
    SessionConfig --> TitanCertificate : vérifie défis CSPRNG
    FrameVerifier --> FIBCCodec : streaming File.slice 16 MiB
    FrameVerifier --> TitanCertificate : valide certificats v1..v1.2
```

---
[← Retour au hub d'architecture](./README.md) · Légende narrative : [`ARCH.md` §4](../ARCH.md#4-paquets-go-workers-natifs-et-types-clés).

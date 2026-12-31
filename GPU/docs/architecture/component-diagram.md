# Diagramme de composants — Types principaux et collaborations (`GPU/`)

Vue `classDiagram` des structures principales de l'orchestrateur Go et du vérificateur WebAssembly (`internal/{cli,sysinfo,protocol,fastpath,dag,fibc,oracle}` et `cmd/titancert-wasm`).

```mermaid
classDiagram
    direction LR

    class Command {
        +Subcommand string
        +Sequence string
        +Targets []uint64
        +Engine string
        +Format string
        +Compact string
        +ParseArgs(args) *Command, error
    }

    class HostInfo {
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

    class DAGPlan {
        +Targets []uint64
        +Nodes []Node
        +PeakLiveNodes int
        +BuildPlan(targets) *Plan, error
    }

    class FastpathRunner {
        +ComputeSingle(ctx, n, opts) *Result, error
        +ComputeDAG(ctx, plan, opts) []*Result, error
        +EstimateR1RAMBytes(n) uint64
    }

    class ProtocolSession {
        +WorkerBinaryPath string
        +ChallengePrimes int
        +RunWorkerProcess(ctx, cfg) *SessionResult, error
    }

    class FIBCCodec {
        +WriteFrame(w, n, bitlen, limbs) int64, error
        +WriteLucasFrame(w, n, bitlen, limbs) int64, error
        +InspectMixedFrameStream(r, primes, fn) error
        +FormatScientific61(bitlen, top, exact, p) string, error
        +VerifyMerkleInclusion(proof) error
    }

    class TitanCertificate {
        +CertVersion string
        +N uint64
        +Sequence string
        +ComputeCertSHA256(c) string, error
        +VerifyCertJSON(raw, opts) *TitanCertificate, error
        +CompareCerts(left, right) []CertDiff, error
    }

    class WASMFrameVerifier {
        +PushChunk(chunk []byte) error
        +Finish() FrameVerifyResult
        +VerifyCertJSON(jsonStr, pubHex, reqSig) CertVerifyResult
    }

    Command --> ExecutionPlan : paramètre PlanOptions
    HostInfo --> ExecutionPlan : alimente budgets RAM/VRAM/NVMe
    Command --> DAGPlan : construit pour list
    Command --> FastpathRunner : délègue R0 / R1
    Command --> ProtocolSession : délègue R2 / R3
    FastpathRunner --> FIBCCodec : encode & sci61
    FastpathRunner --> TitanCertificate : scelle preuve
    ProtocolSession --> FIBCCodec : vérifie trames/Merkle
    ProtocolSession --> TitanCertificate : vérifie défis CSPRNG
    WASMFrameVerifier --> FIBCCodec : streaming File.slice 16 MiB
    WASMFrameVerifier --> TitanCertificate : valide certificats v1..v1.2
```

---
[← Retour au hub d'architecture](./README.md) · Légende narrative : [`ARCH.md` §4](../ARCH.md#4-paquets-go-workers-natifs-et-types-clés).

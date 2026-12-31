# Diagramme de conteneurs — C4 Niveau 2 (`GPU/` FibTitan)

Conteneurs logiques alignés sur les **9 paquets Go non-test** (au sein du DAG `11/13/4`), les **2 workers natifs C++20/CUDA** et le **portail statique WebAssembly**.

```mermaid
C4Container
    title Diagramme de conteneurs — FibTitan (C4 Niveau 2)

    Person(user, "Opérateur / Orchestrateur CLI")

    Container_Boundary(fibtitan_mod, "Module FibTitan (github.com/agbruneau/Fib/GPU)") {
        Container(cmd_cli, "cmd/fibtitan", "Entrée CLI Go", "Gère SIGINT/SIGTERM et délègue à internal/cli.Run")
        Container(cli, "internal/cli", "Orchestration CLI", "Parseur manuel, 8 sous-commandes, harnais campaign, 13 ErrCode*")
        Container(fastpath, "internal/fastpath", "Moteur en processus", "Régimes R0 (uint64) et R1 (Takahashi + Lucas + ComputeDAG)")
        Container(proto, "internal/protocol", "Session IPC JSONL v4", "Commit-Then-Challenge, liste blanche SEC-EXEC-01, lignes <= 4096 o")
        Container(dag, "internal/dag", "Feuille Milestone DAG", "Planification topologique SMALL / ADD_DELTA / TRIPLE / DOUBLE")
        Container(sysinfo, "internal/sysinfo", "Feuille Sonde & Plan", "Sonde RAM/disque/GPU/I-O, profils A/B, calibration VRAM, solveur Toom")
        Container(fibc, "internal/fibc", "Feuille Binaire & Sci", "Trames FIBC/LUCC v1, BoundarySHA256, Merkle RFC 6962, sci61 O(1)")
        Container(oracle, "internal/oracle", "Feuille Oracle Crypto", "ExactBitlen Q128, Binet 832b, Sinclair-7, Pell, TitanCert v1..v1.2, Ed25519")

        Container(worker_cpu, "engines/cpu (fibtitan-cpu)", "Worker C++20", "NTT 15-smooth 24T, SHA-NI/ARMv8.2, Toom-2..6 OOC, SlabFile 3 étages")
        Container(worker_cuda, "engines/cuda (fibtitan-cuda)", "Worker CUDA C++20", "12 kernels sm_80..sm_120 0-spill, GPU-Garner 192b, Toom-2..6 OOC")

        Container(cmd_wasm, "cmd/titancert-wasm", "Module Go/WASM 0-dep", "VerifyCertJSON, CompareCertsJSON et streaming FrameVerifier")
        Container(web_ver, "web/verifier/", "Portail statique ES2022", "Interface hors-ligne Black Dark Orange Brûlé, File.slice() 16 MiB, 0 CDN")
    }

    Rel(user, cmd_cli, "Invoque CLI")
    Rel(cmd_cli, cli, "Importe")
    Rel(cli, dag, "Importe")
    Rel(cli, fastpath, "Importe")
    Rel(cli, fibc, "Importe")
    Rel(cli, oracle, "Importe")
    Rel(cli, proto, "Importe")
    Rel(cli, sysinfo, "Importe")
    Rel(fastpath, fibc, "Importe")
    Rel(fastpath, oracle, "Importe")
    Rel(proto, fibc, "Importe")
    Rel(proto, oracle, "Importe")
    Rel(proto, worker_cpu, "Pilote via stdin/stdout JSONL v4")
    Rel(proto, worker_cuda, "Pilote via stdin/stdout JSONL v4")
    Rel(user, web_ver, "Ouvre localement")
    Rel(web_ver, cmd_wasm, "Appelle en mémoire navigateur")
    Rel(cmd_wasm, fibc, "Importe")
    Rel(cmd_wasm, oracle, "Importe")
```

---
[← Retour au hub d'architecture](./README.md) · Légende narrative : [`ARCH.md` §2](../ARCH.md#2-architecture-de-haut-niveau-clean-architecture).

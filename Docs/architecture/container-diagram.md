# Fédération des conteneurs — C4 Niveau 2 (Plateforme `Fib`)

Organisation du monorepo en **quatre modules Go `1.26.1` sans aucun import croisé**, complétés par les workers natifs C++20/CUDA, le portail WebAssembly et le harnais de gouvernance / preuves formelles.

```mermaid
C4Container
    title Diagramme de conteneurs — Fédération boîte noire Fib (C4 Niveau 2)

    Person(op, "Opérateur / Auditeur")

    Container_Boundary(monorepo, "Monorepo agbruneau/Fibonacci (0 import Go inter-modules)") {
        Container(cockpit_spa, "FibCockpit SPA (Cockpit/web/)", "React 19 / TypeScript / CSS @layer", "Salle de contrôle 7 vues (Black Dark Orange Brûlé, BigInt, MerkleProofTree SVG), embarquée par //go:embed")
        Container(cockpit_srv, "FibCockpit Server (Cockpit/)", "Go 1.26.1 (0-dep, DAG 10/22/2)", "API loopback 127.0.0.1 (22 routes), fetch() SSE <= 5 Hz, sémaphores FIFO, 6 os.Root, Nested Job Objects & wsl_supervisor.py")

        Container(cpu_eng, "FibCalc v6.0.0 (CPU/)", "Go 1.26.1 + ASM amd64/arm64 (DAG 9/7)", "Nat []uint64 sans état global : Fast Doubling, Matrix, Karatsuba -> Fermat FFT -> NTT 3x64 5-smooth, PGO")
        Container(gpu_orch, "FibTitan Orchestrator (GPU/)", "Go 1.26.1 (0-dep, DAG 11/13/4)", "Aiguillage R0/R1 inproc + Milestone DAG, sonde doctor/plan Toom, IPC JSONL v4 Commit-Then-Challenge, campaign")
        Container(gpu_workers, "Workers natifs FibTitan (GPU/engines/)", "C++20 & CUDA C++20 (0 lib externe)", "fibtitan-cpu (24T, SHA-NI/ARMv8.2) & fibtitan-cuda (12 kernels sm_80..sm_120 0-spill), R2 NTT 15-smooth & R3 OOC SlabFile")
        Container(wasm_ver, "Vérificateur WASM (GPU/cmd/titancert-wasm)", "Go -> WebAssembly + ES2022 (0-dep)", "Portail hors-ligne web/verifier/ : VerifyCertJSON, CompareCertsJSON et streaming File.slice() 16 MiB O(1) RAM")

        Container(colab_orch, "FibColab (Colab/)", "Go 1.26.1 (0-dep, DAG 9/10/5)", "Orchestrateur distant opt-in (--provider colab & --provider ssh), cross-build linux/{amd64,arm64}, SessionLease, remote_agent.py")

        Container(gov_gates, "Gouvernance & Preuves (scripts/ & formal/)", "Go 0-dep, Z3 5.4.1, TLA+ TLC 1.8.0", "verify_docs.go (7/7), verify_invariants.go, test-interop, 42 preuves SMT QF_BV, 3 modèles TLA+, 14 mutations")
    }

    Rel(op, cockpit_spa, "Navigue sur http://127.0.0.1:8787")
    Rel(cockpit_spa, cockpit_srv, "Appelle REST JSON + fetch() SSE (X-Cockpit-Token)")
    Rel(cockpit_srv, cpu_eng, "Invoque CLI boîte noire (-machine, -progress-stderr)")
    Rel(cockpit_srv, gpu_orch, "Invoque CLI boîte noire (--json)")
    Rel(cockpit_srv, colab_orch, "Invoque CLI boîte noire (--json, double barrière CU/USD)")
    Rel(gpu_orch, gpu_workers, "Pilote via stdin/stdout JSONL v4 (SEC-EXEC-01)")
    Rel(colab_orch, cpu_eng, "Cross-compile et exécute sur VM distante")
    Rel(colab_orch, gpu_orch, "Cross-compile et exécute avec engines.tar.gz sur VM distante")
    Rel(op, wasm_ver, "Vérifie hors-ligne certificats et trames")
    Rel(gov_gates, cpu_eng, "Vérifie AST, parité et théorèmes SMT/TLA+")
    Rel(gov_gates, gpu_orch, "Vérifie AST, parité et interopérabilité")
    Rel(gov_gates, cockpit_srv, "Vérifie AST, E2E Playwright et TLA+")
    Rel(gov_gates, colab_orch, "Vérifie AST et garde 0 CU / 0 USD")
```

---
[← Retour au hub des vues](./README.md) · Vues détaillées par moteur : [`CPU/docs/architecture/`](../../CPU/docs/architecture/README.md) · [`GPU/docs/architecture/`](../../GPU/docs/architecture/README.md).

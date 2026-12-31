# Vue Sécurité, Frontières STRIDE et Gouvernance Policy-as-Code / HITL

Synthèse visuelle des **trois frontières de confiance au runtime** (ch. 10) et de la **boucle de gouvernance déterministe DevSecOps / AI-DLC** (ch. 14 & ch. 17) qui empêche toute dérive entre code, preuves formelles et documentation.

```mermaid
flowchart TB
    subgraph RUNTIME["Défense en profondeur au Runtime (3 frontières de confiance)"]
        direction LR
        TB1["Frontière 1 : Loopback 127.0.0.1 — Host exact, X-Cockpit-Token 256b temps constant, CrossOriginProtection, CSP self, Tickets 30s, BigInt (THR-01, THR-06, THR-08)"]
        TB2["Frontière 2 : Exécution OS, Stockage & FinOps — SEC-EXEC-01 zéro shell, BuildSanitizedEnv, 6 os.Root, Nested Job Objects, wsl_supervisor.py, garde VHDX/TBW & double barrière CU/USD (THR-02, THR-03, THR-04, THR-09, THR-10)"]
        TB3["Frontière 3 : Preuve Cryptographique & Cloud — Commit-Then-Challenge 16..32 premiers 63b CSPRNG, Q128/Binet/Pell, Merkle RFC 6962, Ed25519 /dev/shm 0600, CompareCerts & SEC-CERT-01 (THR-05, THR-07)"]
        TB1 --> TB2 --> TB3
    end

    subgraph GOV["Gouvernance d'ingénierie Policy-as-Code & AI-DLC (0 CU / 0 USD)"]
        direction LR
        G1["Changement Code / Docs (Humain ou Assistant IA sous skills verify-formal-*)"]
        G2["Portes AST & Contrats : 4 arch_test.go, verify_invariants.go, verify_docs.go 7/7 + --self-test"]
        G3["Suites -race, Couverture > 90 %, Sanitizers C++/CUDA, test-interop & Playwright E2E"]
        G4["Preuves formelles (< 60 s) : gen_smt ast_lock, Z3 QF_BV 42/42 unsat, TLA+ TLC, 14/14 mutations"]
        G5["Approbation HITL Mainteneur -> Intégration main"]
        G1 --> G2 --> G3 --> G4 --> G5
    end

    GOV -.->|"Verrouille mécaniquement"| RUNTIME
```

---
[← Retour au hub des vues](./README.md) · Détails : [`QUALITY_PILLARS.md` §2](../QUALITY_PILLARS.md#2-sécurité-et-modèle-stride-chapitre-10) et [`DEVOPS_AND_VERIFICATION.md`](../DEVOPS_AND_VERIFICATION.md).

# Vue Sécurité, Frontières STRIDE et Gouvernance Policy-as-Code / HITL

Synthèse visuelle des **trois frontières de confiance au runtime** (ch. 10 [[1]](../REFERENCES.md#ref-1)) et de la **boucle de gouvernance déterministe DevSecOps / AI-DLC** (ch. 14 et ch. 17) qui empêche toute dérive entre code, preuves formelles et documentation.

```mermaid
flowchart TB
    subgraph RUNTIME["Défense en profondeur au Runtime (3 frontières de confiance)"]
        direction LR
        TB1["Frontière 1 : Loopback HTTP 127.0.0.1 — 0 TLS, Host exact, X-Cockpit-Token 256b temps constant, CrossOriginProtection, Origin/Sec-Fetch-Site, CSP self, 0 cookie, Tickets 30s, BigInt (THR-01, THR-06, THR-08)"]
        TB2["Frontière 2 : Exécution OS, Stockage & FinOps — SEC-EXEC-01 zéro shell, BuildSanitizedEnv, 6+1 os.Root, Nested Job Objects, wsl_supervisor.py, OpenSSH durci, garde VHDX/TBW & double barrière CU/USD (THR-02, THR-03, THR-04, THR-09, THR-10)"]
        TB3["Frontière 3 : Preuve Cryptographique & Cloud — Commit-Then-Challenge 16..32 premiers 63b CSPRNG, Q128/Binet 832b/Pell, Merkle RFC 6962, Ed25519 /dev/shm 0600, CompareCerts & SEC-CERT-01 (THR-05, THR-07)"]
        TB1 --> TB2 --> TB3
    end

    subgraph GOV["Gouvernance d'ingénierie Policy-as-Code & AI-DLC (0 CU / 0 USD)"]
        direction LR
        G1["Changement Code / Docs (Humain ou Assistant IA sous 3 skills verify-formal-*)"]
        G2["Portes AST & Contrats : 4 arch_test.go, verify_invariants.go, verify_docs.go 7/7 + --self-test"]
        G3["Suites -race, Couverture >= 90 % CPU / > 90 % Go (GPU, Colab, Cockpit), Sanitizers C++/CUDA, test-interop & Playwright E2E (10/10 + 5/5)"]
        G4["Preuves formelles (verify-formal < 60 s : gen_smt ast_lock, Z3 5.4.1 QF_BV 55/55 unsat, rapid/testing.F, TLA+ TLC 1.8.0) & 14/14 mutations (-overlay)"]
        G5["Approbation HITL Mainteneur -> Intégration main"]
        G1 --> G2 --> G3 --> G4 --> G5
    end

    GOV -.->|"Verrouille mécaniquement"| RUNTIME
```

### Cartographie synthétique des contrôles par frontière

| Frontière / Boucle | Menaces STRIDE couvertes | Contrôles déterministes ancrés dans le code |
|---|---|---|
| **Frontière 1 — Loopback HTTP** | `THR-01`, `THR-06`, `THR-08` | `ValidateLoopbackAddr` (`127.0.0.1`/`localhost`/`::1`, `SEC-CKP-01`), `Host` strict, `X-Cockpit-Token` 256 bits (`subtle.ConstantTimeCompare`), `http.CrossOriginProtection` + `Origin` (`http` strict) + `Sec-Fetch-Site`, CSP `'self'`, tickets `30s` à usage unique (`max 1024`), `uint64 -> string` / `BigInt`, `0` CDN. |
| **Frontière 2 — OS, Stockage & FinOps** | `THR-02`, `THR-03`, `THR-04`, `THR-09`, `THR-10` | `SEC-EXEC-01` (`NoShellInjection`), `BuildSanitizedEnv`, **`6` `*os.Root` d'artefacts + `1` `*os.Root` `history/`** (`7` au total), Windows Nested Job Objects (`procSetInformationJobObject`), `wsl_supervisor.py` (`start_new_session` + EOF `stdin` + `realpath`/`commonpath`), OpenSSH durci (`-F none`, `PermitLocalCommand=no`, `--`), garde `min(statfs(spill), statfs("/mnt/c")) - 35 GiB`, `--max-tbw-gib`, double barrière `CU`/`USD` + `leases.json`. |
| **Frontière 3 — Preuve & Cloud** | `THR-05`, `THR-07` | IPC JSONL v4 `Commit-Then-Challenge` (`16..32` premiers 63 bits CSPRNG hors `42 ForbiddenPrimes`), `ExactBitlen`/`ExactBitlenLucas` Q128, Binet 832 bits, Cassini, Pell, Merkle RFC 6962 (`16 MiB`), graine Ed25519 en `/dev/shm` (`0600` + `shred`/`unlink`), `CompareCerts` et statuts honnêtes `SEC-CERT-01`. |
| **Boucle Policy-as-Code / AI-DLC (HITL)** | Prévention de dérive et régressions | `4` `arch_test.go`, `verify_invariants.go`, `verify_docs.go` (`7/7` + `--self-test`), `make verify-formal` (`< 60 s` : `gen_smt.go --check`, `Z3 5.4.1` `55/55` `unsat`, `rapid` + `testing.F`, `TLA+ TLC 1.8.0` sans `-deadlock`), `test-mutations.ps1` (`14/14` `-overlay`), `govulncheck` (`0` CVE) et validation humaine HITL (`--no-verify` interdit). |

---
[← Retour au hub des vues](./README.md) · Détails : [`QUALITY_PILLARS.md` §2](../QUALITY_PILLARS.md#2-sécurité-et-modèle-stride-chapitre-10) et [`DEVOPS_AND_VERIFICATION.md`](../DEVOPS_AND_VERIFICATION.md).

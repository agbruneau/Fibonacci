# Protocole IPC JSONL v4 `Commit-Then-Challenge`

Séquence interactive entre l'orchestrateur Go ([`internal/protocol/protocol.go`](../../../internal/protocol/protocol.go)) et un worker natif en liste blanche `SEC-EXEC-01` (`fibtitan-cpu` ou `fibtitan-cuda`). Toutes les lignes de contrôle sont strictement bornées à `MaxLineBytes = 4096` octets.

```mermaid
sequenceDiagram
    participant Host as "Orchestrateur Go (internal/protocol)"
    participant Worker as "Worker natif (fibtitan-cpu / fibtitan-cuda)"
    participant Oracle as "Oracle indépendant (internal/oracle & fibc)"

    Host->>Worker: INIT (protocol_version=4, sequence, targets, leaf_limbs, regime, compact_mode, spill_dir, dag?)
    loop Étapes de doublage / Toom / Merkle
        Worker-->>Host: PROGRESS (phase, step, total_steps, elapsed_ms) + stderr borné 64 KiB
    end
    Worker->>Host: COMMIT_ITEM (n, bitlen, fibc_sha256/lucc_sha256, boundary_sha256, sci, cassini/step_mod/pell, merkle_root)
    Note over Host,Oracle: L'engagement est figé avant tout tirage aléatoire
    Host->>Oracle: DrawChallengePrimes (16..32 premiers CSPRNG 63 bits hors 42 ForbiddenPrimes, Sinclair-7)
    Host->>Worker: CHALLENGE_ITEM (item_index, primes[16..32])
    Worker->>Host: PROOF_ITEM (item_index, residues[], lucas_residues[])
    Host->>Oracle: Vérifie ExactBitlen Q128, Binet 832b, sci61, Pell, Cassini, M1/M2 et F(N)/L(N) mod p_i
    Worker->>Host: DONE (items_completed, peak_disk_bytes, ram_peak_bytes, io_backend_mode, total_read/write_bytes)
    Note over Host,Worker: Purge 100 % des dalles spill/tmp/checkpoints (D-08) puis scellement atomique TitanCert
```

---
[← Retour au hub d'architecture](../README.md) · Légende narrative : [`ARCH.md` §7D](../../ARCH.md#7d-protocole-ipc-jsonl-v4-titancert-et-vérificateur-wasm).

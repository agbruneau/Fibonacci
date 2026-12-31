# Protocole IPC JSONL v4 `Commit-Then-Challenge`

Séquence interactive entre l'orchestrateur Go ([`internal/protocol/protocol.go`](../../../internal/protocol/protocol.go)) et un worker natif lancé directement avec `--stdio-v4` via la liste blanche d'exécutables sans shell (`SEC-EXEC-01` : `fibtitan-cpu` ou `fibtitan-cuda`, implémenté dans [`engines/common/jsonl_v4.hpp`](../../../engines/common/jsonl_v4.hpp)). Toutes les lignes de contrôle sont strictement bornées à `MaxLineBytes = 4096` octets, la capture `stderr` à `MaxStderrBytes = 64 KiB`, et les témoins modulaires fixes utilisent $M_1 = 2^{63}-25$ et $M_2 = 2^{62}-57$.

```mermaid
sequenceDiagram
    participant Host as "Orchestrateur Go (internal/protocol)"
    participant Worker as "Worker natif (fibtitan-cpu / fibtitan-cuda)"
    participant Oracle as "Oracle indépendant (internal/oracle & fibc)"

    Host->>Worker: INIT (protocol_version=4, mode, sequence?, targets, format, leaf_limbs, regime, compact_mode, spill_dir, checkpoint_dir?, resume_path?, dag?)
    loop Pour chaque cible (item_index = 0..K-1)
        opt Progression asynchrone
            Worker-->>Host: PROGRESS (phase, step, total_steps, elapsed_ms) + stderr borné 64 KiB
        end
        Worker->>Host: COMMIT_ITEM (item_index, n, bitlen, fibc_sha256/lucc_sha256, boundary_sha256, low/top_limbs, sci, parent_cassini_ok, step_mod_ok, lucas_identity_ok?, merkle_root?)
        Host->>Oracle: Valide COMMIT_ITEM avant tout défi (ExactBitlen Q128, BoundarySHA256, low_limbs, Binet 832b, sci61)
        Note over Host,Oracle: L'engagement est figé et validé avant tout tirage aléatoire
        Host->>Oracle: DrawChallengePrimesFrom (16..32 premiers CSPRNG 63 bits hors 42 ForbiddenPrimes, Sinclair-7)
        Host->>Worker: CHALLENGE_ITEM (item_index, primes[16..32])
        Worker->>Host: PROOF_ITEM (item_index, residues[], lucas_residues[])
        Host->>Oracle: Vérifie F(N)/L(N) mod p_i et identité de Pell sur chaque premier
    end
    Worker->>Host: DONE (items_completed, peak_disk_bytes, ram_peak_bytes, io_backend_mode, total_read/write_bytes)
    Note over Host,Oracle: Scellement TitanCert v1/v1.1/v1.2 + vérification streaming .fibc.tmp/.lucc.tmp puis renommage atomique (si --format bin)
    Note over Host,Worker: Purge 100 % des dalles spill, fichiers .tmp et checkpoints non retenus (zéro résidu, D-08) — sur ERROR ou échec, arrêt fail-closed et nettoyage immédiat
```

---
[← Retour au hub d'architecture](../README.md) · Légende narrative : [`ARCH.md` §7D](../../ARCH.md#7d-protocole-ipc-jsonl-v4-titancert-et-vérificateur-wasm).

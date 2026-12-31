# Vue Processus, Intégration et Flux de données (Kruchten `4+1`)

Séquence de bout en bout illustrant la coordination concurrente dans `FibCockpit`, la délégation boîte noire vers `CPU/`, `GPU/` et `Colab/`, le protocole `Commit-Then-Challenge` et la certification croisée sans transfert massif de fichiers `.fibc`/`.lucc`.

```mermaid
sequenceDiagram
    participant UI as "SPA FibCockpit (BigInt)"
    participant Srv as "Serveur & Scheduler Cockpit (127.0.0.1)"
    participant CPU as "FibCalc v6.0.0 (CPU/)"
    participant GPU as "FibTitan Go + Worker CUDA (GPU/)"
    participant Cloud as "FibColab -> VM Colab/SSH (opt-in)"

    UI->>Srv: POST /api/v1/plan (N, sequence=pair, cibles, X-Cockpit-Token)
    Srv-->>UI: Dimensionnement Q128 exact, régimes, RAM/NVMe et estimation CU/USD (0 CU dépensé)

    UI->>Srv: POST /api/v1/jobs (confirm_spend si cible distante)
    Note over Srv: Acquisition ordonnée engineBuildMu.RLock -> heavyLocalSem -> gpuLocalSem / colabSem

    par Voie locale CPU (0 CU)
        Srv->>CPU: fibcalc -n N -algo fast -sequence pair -machine -progress-stderr -cert-out c_cpu.json
        CPU-->>Srv: stderr [worker] -> SSE target.progress (<= 5 Hz)
        CPU-->>Srv: TitanCert v1.2 scellé atomiquement
    and Voie locale GPU / OOC (0 CU)
        Srv->>GPU: fibtitan calc N --sequence pair --json --cert-out c_gpu.json
        Note over GPU: JSONL v4 : INIT -> PROGRESS -> COMMIT_ITEM -> CHALLENGE_ITEM (16..32 premiers 63b) -> PROOF_ITEM -> DONE
        GPU-->>Srv: Purge 100 % des dalles OOC (D-08) + TitanCert v1.2
    and Voie distante opt-in (si confirmée)
        Srv->>Cloud: fibcolab run N --sequence pair --yes-spend-cu --max-cu 10.0
        Note over Cloud: SessionLease -> Ed25519 /dev/shm 0600 -> calcul distant -> purge + StopSession
        Cloud-->>Srv: TitanCert v1.2 signé Ed25519 (< 6 Kio rapatriés sur WAN)
    end

    Srv->>CPU: fibcalc -verify c_cpu.json -compare-cert c_gpu.json -machine
    CPU-->>Srv: CERT_COMPARE: MATCH (parité SHA-256 FIBC + LUCC + identité de Pell)
    Srv-->>UI: SSE job.completed + persistance atomique dans history/jobs.jsonl
```

---
[← Retour au hub des vues](./README.md) · Contrats détaillés : [`DATA_AND_CONTRACTS.md`](../DATA_AND_CONTRACTS.md).

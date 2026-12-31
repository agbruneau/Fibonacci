# Vue Processus, Intégration et Flux de données (Kruchten `4+1`)

Séquence de bout en bout illustrant la coordination concurrente dans `FibCockpit`, la délégation boîte noire vers `CPU/`, `GPU/` et `Colab/`, le protocole `Commit-Then-Challenge` et la certification croisée sans transfert massif de fichiers `.fibc`/`.lucc`.

```mermaid
sequenceDiagram
    participant UI as "SPA FibCockpit (BigInt)"
    participant Srv as "Serveur & Scheduler Cockpit (127.0.0.1)"
    participant CPU as "FibCalc v6.0.0 (CPU/)"
    participant GPU as "FibTitan Go + Worker CUDA (GPU/)"
    participant Cloud as "FibColab v1.0.0 -> VM Colab/SSH (opt-in)"

    UI->>Srv: POST /api/v1/plan (N, sequence=pair, cibles, X-Cockpit-Token)
    Srv-->>UI: Dimensionnement Q128 exact, régimes, RAM/NVMe et estimation CU/USD (0 CU dépensé)

    UI->>Srv: POST /api/v1/jobs (confirm_spend_cu / confirm_spend si cible distante)
    Note over Srv: Acquisition ordonnée engineBuildMu.RLock -> heavyLocalSem -> gpuLocalSem -> colabSem

    par Voie locale CPU (0 CU)
        Srv->>CPU: fibcalc -algo fast -sequence pair -n N -format sci -machine -q -progress-stderr -cert-out c_cpu.json -merkle-chunk 16M
        CPU-->>Srv: stderr [worker] -> SSE target.progress (<= 5 Hz)
        CPU-->>Srv: TitanCert v1.2 scellé atomiquement
    and Voie locale GPU / OOC (0 CU)
        Srv->>GPU: fibtitan calc N --engine cuda --sequence pair --format sci --json --merkle-chunk 16M --cert-out c_gpu.json
        Note over GPU: JSONL v4 : INIT -> PROGRESS -> COMMIT_ITEM -> CHALLENGE_ITEM (16..32 premiers 63b) -> PROOF_ITEM -> DONE
        GPU-->>Srv: Purge 100 % des dalles OOC (D-08) + TitanCert v1.2
    and Voie distante opt-in (si confirmée)
        Srv->>Cloud: fibcolab run N --mode gpu --sequence pair --gpu L4 --yes-spend-cu --max-cu 10.0 --merkle-chunk 16M --json
        Note over Cloud: SessionLease -> Ed25519 /dev/shm 0600 -> calcul distant -> purge D-08 + StopSession (ou notice SSH)
        Cloud-->>Srv: TitanCert v1.2 signé Ed25519 (<= 6 KiB rapatriés sur WAN)
    end

    Srv->>CPU: fibcalc -verify c_cpu.json -compare-cert c_gpu.json -machine
    CPU-->>Srv: CERT_COMPARE: MATCH (parité SHA-256 FIBC + LUCC + Merkle + identité de Pell)
    Srv-->>UI: SSE job.updated (status=completed) + persistance atomique dans history/jobs.jsonl
```

### Matrice des canaux d'intégration

| Canal | Acteurs | Protocole et garde-fous clés |
|---|---|---|
| **HTTP REST & `fetch()` SSE** | SPA `Cockpit/web/` ↔ `Cockpit/internal/api` | `22` points de terminaison `/api/v1/*` (`21` REST + `1` SSE) sur HTTP loopback strict (`127.0.0.1`), en-tête `X-Cockpit-Token` 256 bits, `0` cookie / `0` `EventSource`, flux SSE `snapshot`, `job.updated`, `target.progress` (`>= 200 ms` / `<= 5 Hz`), `target.log`, `colab.status` avec reprise `Last-Event-ID`, encodage `uint64 -> string` / `BigInt`. |
| **CLI boîte noire locale** | `Cockpit/` ou opérateur → `fibcalc`, `fibtitan`, `fibcolab` | Invocation directe sans shell (`SEC-EXEC-01`), `BuildSanitizedEnv`, sorties structurées `-machine` / `--json`, progression normalisée `stderr` `[worker] phase=... step=s/t elapsed=...ms`, tampons bornés. |
| **IPC natif JSONL v4** | `GPU/internal/protocol` ↔ `fibtitan-{cpu,cuda}` | Protocole `stdin`/`stdout` `--stdio-v4` `Commit-Then-Challenge` (`MaxLineBytes = 4096 o`, `stderr <= 64 KiB`, `16..32` premiers 63 bits tirés après `COMMIT_ITEM`). |
| **Transport Colab opt-in** | `Colab/` → `google-colab-cli >= 0.8.1` → VM Colab | Sous Windows via `wsl.exe -e` sans shell (`WSLENV`), ADC 4 scopes, agent embarqué `remote_agent.py` (`AgentSpec.Nonce`, `killpg`), schéma `fibcolab-v1`, graine Ed25519 en `/dev/shm` (`dir_fd` + `O_NOFOLLOW` + `0600`, `shred_file` `64 KiB`), plafond `--max-pull-bytes 64 MiB`, sous-contextes `SessionLease.Release()` (`< 30 s`, `3` tentatives). |
| **Transport OpenSSH durci** | `Colab/` (`--provider ssh`) → VM GPU NVMe | `ssh` direct sans shell (`-F none`, `StrictHostKeyChecking=yes`, `ClearAllForwardings=yes`, `ForwardAgent=no`, `ForwardX11=no`, `ControlMaster=no`, `GlobalKnownHostsFile=none`, `PermitLocalCommand=no`, `--`), amorce constante `/usr/bin/python3 -I -c`, garde `USD/h` (`<= 12h` / `<= 24h`), reprise `--resume`/`--resume-run-id`, purge `D-08` + `teardown_notice`. |
| **Vérification hors-ligne WASM** | Navigateur ↔ `GPU/build/verifier/titancert.wasm` | Exécution 100 % locale sans serveur ni réseau : `VerifyCertJSON`, `CompareCertsJSON`, `VerifyMerkleInclusionJSON` et `FrameVerifier` par tranches `File.slice()` `16 MiB` en RAM $O(1)$. |

---
[← Retour au hub des vues](./README.md) · Contrats détaillés : [`DATA_AND_CONTRACTS.md`](../DATA_AND_CONTRACTS.md).

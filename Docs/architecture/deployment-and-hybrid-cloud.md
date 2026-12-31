# Vue Déploiement et Cloud Hybride (*Solutions Architect's Handbook*, ch. 5 & 17)

Topologie physique et logique articulant le **poste de travail souverain Windows 11 / WSL2** (`0 CU / 0 USD`), le **débordement cloud éphémère opt-in** (Google Colab ADC ou VM GPU NVMe via OpenSSH durci) et les **artefacts de distribution portables** (Docker distroless et vérificateur WebAssembly hors-ligne).

```mermaid
flowchart TB
    subgraph WIN11["Nœud 1 — Hôte Windows 11 (Souverain, 0 CU / 0 USD)"]
        BRW["Navigateur local (SPA FibCockpit ou Portail WASM build/verifier/)"]
        CKP["cockpit.exe (-tags embed_web) lié exclusivement à 127.0.0.1:8787"]
        WINBIN["Binaires natifs Windows : fibcalc.exe (-pgo=auto), fibtitan.exe (R0/R1), fibcolab.exe"]
        NTFS["Stockage NTFS confiné par 6 poignées os.Root (certs/, exports/, checkpoints/, leases/, contracts/ RO, jobs.jsonl)"]
    end

    subgraph WSL2["Nœud 2 — Sous-système WSL2 Ubuntu 24.04 LTS (Pont sans shell)"]
        WSLSUP["wsl_supervisor.py (os.setsid, surveillance EOF stdin, anti-symlink realpath)"]
        LINBIN["Binaires Linux : fibtitan, fibtitan-cpu (C++20), fibtitan-cuda (--cudart static), fibcalc"]
        EXT4["Volume VHDX SparseFile ext4 (/var/tmp/...) : SlabFile io_uring / O_DIRECT + PUNCH_HOLE (Profil A ~412 GiB / Profil B >= 1 To)"]
        GPUWDDM["GPU NVIDIA local sous WDDM (sm_80..sm_120, plafond sûr ~12,25 GiB VRAM)"]
    end

    subgraph CLOUD["Nœud 3 — Accélérateur distant éphémère opt-in (0 CU / 0 USD par défaut)"]
        COLABVM["VM Google Colab Ubuntu 24.04 (T4 / L4 / A100 / H100 / G4, <= 50m, ADC 4 scopes)"]
        SSHVM["VM GPU NVMe dédiée via OpenSSH durci (--provider ssh, x86_64/aarch64, <= 12h/24h, Profil B >= 1 To)"]
        SHM["RAM distante /dev/shm (0600, graine Ed25519 effacée en defer) + purge D-08"]
    end

    subgraph DIST["Cibles de distribution autonomes"]
        DOCKER["Image OCI multi-arch CPU/Dockerfile (gcr.io/distroless/base-debian12, nonroot:nonroot)"]
    end

    BRW <-->|"HTTP/SSE loopback"| CKP
    CKP --> WINBIN
    CKP --> NTFS
    CKP -->|"wsl.exe -e (pipes stdio, 0 shell)"| WSLSUP
    WSLSUP --> LINBIN
    LINBIN --> EXT4
    LINBIN --> GPUWDDM
    WINBIN -.->|"Egress HTTPS/TLS ADC ou OpenSSH durci (double barrière CU/USD)"| COLABVM
    WINBIN -.->|"Egress OpenSSH durci (-F none, PermitLocalCommand=no)"| SSHVM
    COLABVM --> SHM
    SSHVM --> SHM
```

---
[← Retour au hub des vues](./README.md) · Narration associée : [`SAD.md` §4.4](../SAD.md#44-architecture-dinfrastructure-et-déploiement-hybride).

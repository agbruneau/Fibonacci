# Vue Déploiement et Cloud Hybride (*Solutions Architect's Handbook*, ch. 5 et 17)

Topologie physique et logique articulant le **poste de travail souverain Windows 11 / WSL2 ou Linux natif** (`0 CU / 0 USD`), le **débordement cloud éphémère opt-in** (Google Colab ADC ou VM GPU NVMe via OpenSSH durci) et les **artefacts de distribution autonomes** (image OCI distroless et bundle WebAssembly hors-ligne).

```mermaid
flowchart TB
    subgraph WIN11["Nœud 1 — Hôte Windows 11 (Souverain, 0 CU / 0 USD)"]
        BRW["Navigateur local (SPA FibCockpit ou Portail WASM GPU/build/verifier/)"]
        CKP["cockpit.exe (-tags embed_web) en HTTP loopback strict 127.0.0.1:8787 (0 TLS)"]
        WINBIN["Binaires natifs Windows : fibcalc.exe (-pgo=auto), fibtitan.exe (R0/R1), fibcolab.exe"]
        NTFS["Stockage NTFS confiné par os.Root : 6 artefacts (certs/, exports/, spill/, checkpoints/, leases/, GPU/contracts/ RO) + 1 historique (history/jobs.jsonl)"]
    end

    subgraph WSL2["Nœud 2 — Sous-système WSL2 Ubuntu 24.04 LTS (ou hôte Linux natif x86_64/aarch64)"]
        WSLSUP["wsl_supervisor.py (start_new_session/setsid, surveillance EOF stdin, anti-symlink realpath/commonpath)"]
        LINBIN["Binaires Linux : fibtitan, fibtitan-cpu (C++20), fibtitan-cuda (--cudart static), fibcalc, colab CLI v0.8.1"]
        EXT4["Volume ext4 VHDX SparseFile (/var/tmp/fibcockpit/) : SlabFile 3 étages (io_uring / pread_pool / fadvise) + PUNCH_HOLE (Profil A ~412 GiB / Profil B >= 515 GiB)"]
        GPUWDDM["GPU NVIDIA local sous WDDM ou Linux (sm_80..sm_120, plafond sûr ~12,25 GiB VRAM WDDM)"]
    end

    subgraph CLOUD["Nœud 3 — Accélérateur distant éphémère opt-in (0 CU / 0 USD par défaut)"]
        COLABVM["VM Google Colab Ubuntu 24.04 (T4 / L4 / A100 / H100 / G4 / CPU, <= 50m, ADC 4 scopes)"]
        SSHVM["VM GPU NVMe dédiée via OpenSSH durci (--provider ssh, x86_64/aarch64, <= 12h/24h, Profil B >= 1 To)"]
        SHM["RAM distante /dev/shm (0600, graine Ed25519 effacée en defer) + purge D-08"]
    end

    subgraph DIST["Cibles de distribution autonomes (0 dépendance tierce au runtime)"]
        DOCKER["Image OCI multi-arch CPU/Dockerfile (gcr.io/distroless/base-debian12@sha256, CGO_ENABLED=0 -pgo=auto, nonroot:nonroot)"]
        WASMBUN["Bundle statique GPU/build/verifier/ (titancert.wasm + wasm_exec.js + web/verifier/, 0 CDN)"]
    end

    BRW <-->|"HTTP/SSE loopback (0 TLS)"| CKP
    CKP --> WINBIN
    CKP --> NTFS
    CKP -->|"wsl.exe -e (pipes stdio, 0 shell)"| WSLSUP
    WSLSUP --> LINBIN
    LINBIN --> EXT4
    LINBIN --> GPUWDDM
    WINBIN -.->|"wsl.exe -e colab -> HTTPS/TLS ADC (double barrière CU)"| COLABVM
    WINBIN -.->|"Egress OpenSSH durci (-F none, PermitLocalCommand=no, double barrière USD/h)"| SSHVM
    COLABVM --> SHM
    SSHVM --> SHM
    WASMBUN -.->|"Ouverture locale hors-ligne"| BRW
```

### Profils de déploiement, barèmes FinOps et contraintes matérielles

| Environnement | Artefacts déployés | Coût & Barrière FinOps | Stockage & Limites clés |
|---|---|---|---|
| **Windows 11 + WSL2** (poste de référence) | `cockpit.exe`, `fibcalc.exe`, `fibtitan.exe`, `fibcolab.exe` (NTFS) + workers Linux `fibtitan-{cpu,cuda}` (WSL2) | **`0 CU / 0 USD`** (hors-ligne par défaut) | `6+1` `*os.Root` NTFS ; spill WSL2 exclusivement sur `ext4` `/var/tmp/fibcockpit/` ; garde `min(statfs(spill), statfs("/mnt/c")) - 35 GiB` ; Profil A `~412 GiB` / Profil B `>= 515 GiB` libres (`>= 1 To` NVMe) ; VRAM WDDM `~12,25 GiB` |
| **Linux natif** (`x86_64` / `aarch64`) | Les 4 binaires Go `1.26.1` + `fibtitan-cpu` (`-march=x86-64-v3` ou `armv8.2-a`) + `fibtitan-cuda` (`--cudart static`) | **`0 CU / 0 USD`** | Aucune couche `wsl.exe` ; `SlabFile` 3 étages (`io_uring_direct` → `pread_pool_direct` `O_DIRECT` → `buffered_fadvise`) ; purge `D-08` garantie |
| **Google Colab** (`--provider colab`) | Cross-build `linux/amd64` (`fibcalc`, `fibtitan`, `engines.tar.gz`) + `remote_agent.py` via `google-colab-cli >= 0.8.1` | Opt-in `--yes-spend-cu` ; barèmes `RateVersion = "2026-12-23"` : `L4 = 3,09 CU/h`, `A100 = 13,10 CU/h` (estimés non mesurés `T4=1,96`, `G4=18,0`, `H100=25,0`, `CPU=0,10`, rejetés sans `--burn-rate` / `--allow-unmeasured`) ; défaut `--max-cu 10.0` (max `50.0`), marge `45s`, `--keep-session` borné par `--ttl <= 50m` | Fenêtre proxy `60m` → plafond `--timeout <= 50m`, `N < 2T` ; baux suivis dans `leases.json` (verrou inter-processus `Flock`/lockfile) ; sous-contextes `SessionLease.Release()` (`< 30s`, `StopSession` à 3 tentatives `1s/3s/7s`) ; `/dev/shm` `dir_fd`+`O_NOFOLLOW` `0600` purgé (`shred_file` `64 KiB`) |
| **VM GPU NVMe OpenSSH** (`--provider ssh`) | Cross-build `linux/{amd64,arm64}` selon `uname -m` + `engines.tar.gz` + `remote_agent.py` (refus *fail-closed* CUDA sur `aarch64`) | Opt-in `--yes-spend-usd`, `--hourly-rate-usd > 0`, `--max-usd` défaut `5.00` (max `100.0`) ; **résiliation manuelle de la VM chez le fournisseur (`teardown_notice`)** | OpenSSH durci (`ForwardAgent=no`, `ForwardX11=no`, `ControlMaster=no`, `GlobalKnownHostsFile=none`) ; `--timeout <= 12h` par palier, `--campaign-timeout <= 24h` ; `--remote-work-dir` défaut `/var/tmp/fibcolab` (Profil B `>= 1 To`), reprise `--resume`/`--resume-run-id` ; purge `/dev/shm` + spill `D-08` |
| **Distribution autonome** | `CPU/Dockerfile` (`gcr.io/distroless/base-debian12@sha256`, `nonroot:nonroot`) · `GPU/build/verifier/` (`titancert.wasm`) | **`0 CU / 0 USD`**, binaire statique (`CGO_ENABLED=0`) / WASM `0-dep` | Image OCI reproductible (`BUILD_DATE` dérivée de `SOURCE_DATE_EPOCH`, `0 apt-get`) ; portail WASM `0` serveur / `0` CDN (`File.slice()` `16 MiB` RAM $O(1)$) |

---
[← Retour au hub des vues](./README.md) · Narration associée : [`SAD.md` §4.4](../SAD.md#44-architecture-dinfrastructure-et-déploiement-hybride).

# 8. Infrastructure, Déploiement, Capacité et Réversibilité

> **Chapitre 8 du Dossier d'Architecture de Solution (DAS 2027)** · **Solution** : Plateforme `Fib` ([`agbruneau/Fibonacci`](../../README.md), modules Go `github.com/agbruneau/Fib/*`) · **Profil actif** : `criticality_tier: T2_IMPORTANT`, `has_external_saas_or_third_party: true` ([`00-gouvernance.md`](00-gouvernance.md) §0.5) — **section `8.5` activée en mode renforcé**.
> **Socle normatif** : [`01-contexte-moteurs.md`](01-contexte-moteurs.md) (`INV-01..12`, `QAS-01..11`), [`02-contexte-c4.md`](02-contexte-c4.md) (`FLX-01..09`, `TB-1..3`), [`03-applicatif-c4.md`](03-applicatif-c4.md), [`04-interoperabilite.md`](04-interoperabilite.md), [`05-donnees.md`](05-donnees.md), [`06-cognitif-agentique.md`](06-cognitif-agentique.md), [`13-moteurs-calcul-fibonacci.md`](13-moteurs-calcul-fibonacci.md#133-moteur-gpu--fibtitan--du-registre-64-bits-à-lout-of-core-nvme), [`annexes/A1-glossaire.md`](annexes/A1-glossaire.md) et [`Docs/architecture/deployment-and-hybrid-cloud.md`](../architecture/deployment-and-hybrid-cloud.md).
> **En un coup d'œil** : L'infrastructure repose sur un **poste souverain local** (Windows 11 + WSL2 Ubuntu 24.04 + GPU NVIDIA, ou Linux natif, `0 CU / 0 USD`, `RTO = 0` hors-ligne), complété sur consentement opt-in explicite par un **débordement GPU éphémère** (Google Colab `<= 50 m` ou VM GPU NVMe OpenSSH `<= 12 h`/`24 h`) et deux artefacts autonomes (image OCI distroless et bundle WASM). La réversibilité est immédiate grâce aux formats ouverts (`FIBC`/`LUCC`/`TitanCert`), à la politique `0-dep` (`ADR-002`) et à un *egress* WAN borné à `<= 6 KiB` par certificat.

---

## 8.1. Vue de déploiement (C4 — *Deployment View*) et résidence effective des charges

**Synthèse exécutive.** La topologie de déploiement sépare strictement les charges locales souveraines (exécutées sans connexion Internet ni exposition réseau externe) des nœuds cloud éphémères opt-in. Aucun sous-réseau cloud permanent, VPN dédié, répartiteur de charge ou cluster multi-régions n'est requis dans le modèle opérationnel courant (`[VÉRIFIÉ]`).

```plantuml
@startuml
!include https://raw.githubusercontent.com/plantuml-stdlib/C4-PlantUML/master/C4_Deployment.puml

LAYOUT_WITH_LEGEND()

title Vue de Déploiement Hybride — Plateforme Fib (C4 Deployment)

Deployment_Node(win11, "Poste souverain Windows 11 (amd64)", "0 CU / 0 USD - Hors-ligne par défaut") {
    Deployment_Node(win_browser, "Navigateur local", "Edge / Chrome / Firefox") {
        Container(spa_ui, "SPA FibCockpit & Portail WASM", "React 19 / TypeScript ou ES2022 + titancert.wasm", "7 vues WCAG AAA (BigInt) ou vérification File.slice() 16 MiB O(1) RAM")
    }
    Deployment_Node(win_host, "Runtime natif Windows 11", "HTTP Loopback strict 127.0.0.1:8787 (0 TLS)") {
        Container(ckp_exe, "cockpit.exe", "Go 1.26.1 (-tags embed_web, 0-dep)", "22 routes /api/v1/* (21 REST + 1 fetch() SSE <= 5 Hz), Nested Job Objects")
        Container(win_bins, "Binaires natifs Windows", "fibcalc.exe (-pgo=auto), fibtitan.exe (R0/R1), fibcolab.exe", "Exécution directe sans shell (SEC-EXEC-01, BuildSanitizedEnv)")
        ContainerDb(ntfs_roots, "Stockage NTFS confiné (6+1 *os.Root)", "NTFS local (0600 / ACLs)", "certs/, exports/, spill/, checkpoints/, leases/, GPU/contracts/ RO + history/jobs.jsonl")
    }
    Deployment_Node(wsl2, "Sous-système WSL2 Ubuntu 24.04 LTS (ou hôte Linux natif x86_64/aarch64)", "Noyau Linux - VHDX SparseFile ext4") {
        Container(wsl_sup, "wsl_supervisor.py", "Python 3 stdlib", "os.setsid(), watchdog EOF stdin, anti-symlink realpath/commonpath, purge ext4")
        Container(lin_workers, "Moteurs & Workers natifs Linux", "fibtitan, fibtitan-cpu (C++20), fibtitan-cuda (--cudart static), fibcalc, colab CLI v0.8.1", "R2 NTT 15-smooth & R3 OOC ; 0 lib C++ tierce, 0 zmm, 0 spill PTX")
        ContainerDb(ext4_spill, "Volume ext4 (/var/tmp/fibcockpit/ ou /var/tmp/fibtitan_spill)", "ext4 natif sur VHDX SparseFile", "SlabFile 3 étages (io_uring_direct / pread_pool_direct / buffered_fadvise) + PUNCH_HOLE")
        Container(gpu_local, "GPU NVIDIA local", "CUDA sm_80..sm_120 (<= 20 GiB VRAM : plafond 12,25 GiB / test <= 12,5 GiB)", "12 kernels chauds 0 spill PTX, GPU-Garner 192 bits")
    }
}

Deployment_Node(cloud_colab, "Google Colab - Burst opt-in (Région dynamique Google)", "VM Ubuntu 24.04 x86_64 - <= 50 m - Double barrière CU") {
    Container(colab_run, "Agent & Binaires Colab", "remote_agent.py + fibcalc/fibtitan linux/amd64 + engines.tar.gz", "Tiers T4/L4/A100/H100/G4/CPU ; SessionLease + leases.json")
    ContainerDb(colab_shm, "RAM /dev/shm & Spill éphémère", "tmpfs 0600 + disque VM", "Graine Ed25519 shred+unlink en defer ; purge D-08 (0 o résiduel)")
}

Deployment_Node(cloud_ssh, "VM GPU NVMe OpenSSH - Burst opt-in (Hôte opérateur)", "Linux x86_64/aarch64 - <= 12 h/24 h - Double barrière USD/h") {
    Container(ssh_run, "Agent & Binaires SSH", "remote_agent.py (/usr/bin/python3 -I) + fibcalc/fibtitan linux/{amd64,arm64}", "Campagnes Profil B (>= 1 To NVMe) ; arrêt manuel console (teardown_notice)")
    ContainerDb(ssh_shm, "RAM /dev/shm & /var/tmp/fibcolab", "tmpfs 0600 + NVMe local", "Checkpoints --resume, shred Ed25519 et purge D-08")
}

Deployment_Node(dist_targets, "Artefacts de distribution autonomes", "0 dépendance tierce au runtime") {
    Container(oci_img, "Image OCI FibCalc (CPU/Dockerfile)", "gcr.io/distroless/base-debian12@sha256 (linux/amd64, linux/arm64)", "CGO_ENABLED=0 -pgo=auto -trimpath, USER nonroot:nonroot, 0 apt-get")
    Container(wasm_pkg, "Bundle statique WASM (GPU/build/verifier/)", "titancert.wasm + wasm_exec.js + ES2022", "0 CDN, 0 backend, 0 package.json")
}

Rel(spa_ui, ckp_exe, "API REST + fetch() SSE", "HTTP loopback 127.0.0.1 (0 TLS, X-Cockpit-Token)")
Rel(ckp_exe, win_bins, "Invoque en boîte noire", "OS argv / SEC-EXEC-01")
Rel(ckp_exe, ntfs_roots, "Lit/écrit atomiquement", "6+1 *os.Root")
Rel(ckp_exe, wsl_sup, "Délègue workers & purge WSL2", "wsl.exe -e (stdio, 0 shell)")
Rel(wsl_sup, lin_workers, "Supervise groupes de processus", "POSIX setsid / SIGTERM-SIGKILL")
Rel(lin_workers, ext4_spill, "Dalles OOC & checkpoints", "SlabFile 3 étages / PUNCH_HOLE")
Rel(lin_workers, gpu_local, "Exécute NTT 15-smooth / Garner", "IPC JSONL v4 + CUDA")
Rel(win_bins, colab_run, "Provisionne & certifie (opt-in CU)", "wsl.exe -> colab CLI -> HTTPS/TLS ADC")
Rel(colab_run, colab_shm, "Signe Ed25519 & purge D-08", "RAM 0600 + unlink")
Rel(win_bins, ssh_run, "Orchestre & certifie (opt-in USD/h)", "OpenSSH durci TCP/22")
Rel(ssh_run, ssh_shm, "Signe Ed25519, spill & purge D-08", "RAM 0600 + ext4")
Rel(wasm_pkg, spa_ui, "Chargement local hors-ligne", "File.slice() 16 MiB")

@enduml
```

### Matrice des nœuds, environnements, stockage et résidence effective des données

| Nœud / Environnement | Charges déployées | Réseau & isolation | Stockage & profil capacitif | Résidence effective des charges & données | État |
|---|---|---|---|---|---|
| **Hôte Windows 11 (`amd64`)** | `cockpit.exe` (`-tags embed_web`), `fibcalc.exe`, `fibtitan.exe` (`R0`/`R1`), `fibcolab.exe`, [`scripts/campaign-win.ps1`](../../scripts/campaign-win.ps1) | Loopback strict `127.0.0.1:8787` (`localhost`/`::1`, `0` TLS, `SEC-CKP-01`), `0` port entrant réseau | NTFS confiné par `6+1` `*os.Root` (`certs/`, `exports/`, `spill/`, `checkpoints/`, `leases/`, `GPU/contracts/` RO, `history/jobs.jsonl`) | `100 %` poste local souverain (aucun transfert externe par défaut) | `[VÉRIFIÉ]` / `[MESURÉ]` |
| **Sous-système WSL2 Ubuntu 24.04 (`x86_64`)** | `wsl_supervisor.py`, `fibtitan`, `fibtitan-cpu`, `fibtitan-cuda`, `fibcalc`, `google-colab-cli >= 0.8.1` | Pont `wsl.exe -e` sans shell (`stdio` pipes + `WSLENV`), GPU NVIDIA exposé via WDDM (`/usr/lib/wsl/lib`) | `ext4` natif sur VHDX `SparseFile` (`/var/tmp/fibcockpit/` ou `/var/tmp/fibtitan_spill`, jamais `/mnt/c`) : **Profil A** `~412 GiB` utiles / **Profil B** `>= 515 GiB` | `100 %` poste local ; purge `D-08` (`0 o` résiduel) et restitution VHDX `>= 90 %` (`100,19 %` mesuré sur `F(1T)`, `E-04` clos) | `[VÉRIFIÉ]` / `[MESURÉ]` (`500B`, `1T`), `[PROJETÉ]` (`1,5T+`) |
| **Hôte Linux natif (`x86_64` / `aarch64`)** | Les 4 binaires Go `1.26.1` + `fibtitan-cpu` (`x86-64-v3`/`armv8.2-a`) + `fibtitan-cuda` (`x86_64` hôte) | Loopback `127.0.0.1` (`Cockpit/`), aucune couche `wsl.exe` | Volume `ext4`/`xfs` NVMe local, `SlabFile` 3 étages (`io_uring_direct` → `pread_pool_direct` → `buffered_fadvise`) | `100 %` hôte local sans couche VHDX | `[VÉRIFIÉ]` |
| **VM Google Colab (`--provider colab`, opt-in)** | Cross-build `linux/amd64` (`fibcalc`, `fibtitan`), `engines.tar.gz`, `remote_agent.py` ; compilation `-arch=native` si GPU hors fatbinary (`T4` `sm_75`) | Egress HTTPS/TLS via `google-colab-cli` + Google Cloud ADC (`4` scopes) ; aucun flux entrant vers le poste | Disque VM éphémère + RAM `/dev/shm` (`0600`, `O_NOFOLLOW`) ; Google Drive (`fuse.drivefs`) interdit | **Région choisie dynamiquement par Google** (non épinglable dans `google-colab-cli`) ; seuls binaires + $N$ transitent, retour `<= 6 KiB` (`TitanCert`), purge `/dev/shm` + `D-08` | `[MESURÉ]` (`F(10B)` `0,04 CU`) |
| **VM GPU NVMe OpenSSH (`--provider ssh`, opt-in)** | Cross-build `linux/{amd64,arm64}` selon `uname -m` (refus *fail-closed* CUDA sur `aarch64` `ErrCUDAAarch64Unsupported`), `engines.tar.gz`, `remote_agent.py` (`/usr/bin/python3 -I`) | OpenSSH durci TCP/22 (ou `-p`, `-F none`, `StrictHostKeyChecking=yes`, `ClearAllForwardings=yes`, `ForwardAgent=no`, `ForwardX11=no`, `ControlMaster=no`, `GlobalKnownHostsFile=none`, `PermitLocalCommand=no`) | `--remote-work-dir` (défaut `/var/tmp/fibcolab`, cible **Profil B `>= 1 To` NVMe**, reprise `--resume`/`--resume-run-id`) + RAM `/dev/shm` (`dir_fd`+`O_NOFOLLOW` `0600`) | **Entièrement déterminée par l'hôte `--ssh-host` choisi par l'opérateur** ; retour `campaign_report.json` + `TitanCert` (`<= 6 KiB`), purge `D-08` (`64 KiB`), résiliation VM manuelle (`teardown_notice`) | `[VÉRIFIÉ]` (livrée) / `[PROJETÉ]` (`Profil B`) |
| **Distribution autonome (OCI & WASM)** | Image OCI [`CPU/Dockerfile`](../../CPU/Dockerfile) (`linux/amd64`, `linux/arm64`) · Bundle `GPU/build/verifier/` (`titancert.wasm`) | Aucun port réseau ouvert ; bundle WASM `0` requête sortante (`Playwright 5/5`) | Image distroless immuable lecture seule (`nonroot:nonroot`) ; fichiers auditeur lus localement via `File.slice()` `16 MiB` | `100 %` local sur l'hôte de l'exécutant ou du navigateur auditeur | `[VÉRIFIÉ]` |

---

## 8.2. Chaîne CI/CD, *Infrastructure-as-Code* (IaC) et promotion d'artefacts immuables

**Synthèse exécutive.** Suite au retrait volontaire des workflows GitHub Actions `.github/workflows/{ci,release}.yml` (commits `e4603dc` / `ea562e9`), la plateforme `Fib` opère comme une **plateforme développeur locale autonome (*Self-Contained Local IDP*)** exécutée à `0 CU / 0 USD` ([`Docs/DEVOPS_AND_VERIFICATION.md`](../DEVOPS_AND_VERIFICATION.md) §1). L'ensemble de l'outillage de build, de lint, de conteneurisation et de preuve formelle est versionné et épinglé dans le dépôt.

### Inventaire normatif de l'IaC, des chaînes de build et de la reproductibilité (`[VÉRIFIÉ]`)

| Couche / Artefact | Fichiers sources versionnés | Mécanismes de reproductibilité et garde-fous |
|---|---|---|
| **Portes qualité monorepo (`9` étapes)** | [`Makefile`](../../Makefile), [`scripts/check.ps1`](../../scripts/check.ps1), [`scripts/check.sh`](../../scripts/check.sh) | (1) Sync 4 voies `*/scripts/tools.env` (`GOLANGCI_LINT`, `GOVULNCHECK`), (2) liens Markdown racine, (3) `verify_docs.go` (`7/7` + `--self-test`) & `verify_invariants.go --module all` (`--self-test`), (4–7) portes `CPU/`, `GPU/`, `Colab/` (`0 CU`), `Cockpit/` (`0 CU`, bascule auto `--go-only` sous WSL2 sans Node `>= 22` + `pnpm` Linux natif), (8) `test-interop`. Sélection automatique d'une toolchain Go `>= 1.26` avec `GOTOOLCHAIN=local`. |
| **Épinglage multi-modules (`tools.env`)** | `CPU/`, `GPU/`, `Colab/`, `Cockpit/` `scripts/tools.env` + [`formal/tools.env`](../../formal/tools.env) | `go 1.26.1` sur `4` `go.mod` ; `golangci-lint@v2.15.0`, `govulncheck@v1.7.0` synchronisés 4 voies (+ `gosec@v2.30.0`, `benchstat@v0.0.0-20260825160852-19be9d8e6c70` dans `CPU/`) ; `Z3 5.4.1` et `tla2tools.jar 1.8.0` épinglés par URL exacte et digest SHA-256 ; `Cockpit/web/pnpm-lock.yaml` (`--frozen-lockfile`). |
| **Conteneur OCI multi-arch (`CPU/`)** | [`CPU/Dockerfile`](../../CPU/Dockerfile), [`CPU/docs/BUILD.md`](../../CPU/docs/BUILD.md) | Builder `golang:1.26-bookworm@sha256:9fdc884aacc3bec89b20ffc69f4bb369c78210e3e4f600387b5128b12c199f81` → runtime `gcr.io/distroless/base-debian12@sha256:fabbf1c0c357a3d42550111351daed089b20a2c954df13ee2fcff60602515e84` (`linux/amd64`, `linux/arm64`) ; `CGO_ENABLED=0 -pgo=auto -trimpath -buildvcs=false`, `BUILD_DATE` dérivée de `SOURCE_DATE_EPOCH`, `USER nonroot:nonroot`, `0 apt-get`, embarque `CPU/LICENSE` et `CPU/NOTICE` ; parité `-ldflags` verrouillée par `DockerfileMakefileLdflagsParity`. |
| **Environnement de développement** | [`CPU/.devcontainer/devcontainer.json`](../../CPU/.devcontainer/devcontainer.json) | `mcr.microsoft.com/devcontainers/go:1.26-bookworm`, `build-essential`, `CGO_ENABLED=1` (`-race`), `GOFLAGS=-trimpath`, `go.toolsManagement.autoUpdate: false`. |
| **Binaires Go & SPA embarquée** | `CPU/Makefile`, `GPU/Makefile`, `Colab/Makefile`, `Cockpit/Makefile` | `CPU/` : `-pgo=auto` (`default.pgo`, `253 372 o`, gain ABBA `-2,59 %`), `6` cibles `make build-all` (`linux`/`windows`/`darwin` × `amd64`/`arm64`) + `linux/386` + `-tags purego`. `Cockpit/` : `pnpm --dir web build` puis `go build -tags embed_web -trimpath` (`0` Node au runtime ; build dev `!embed_web` sans frontend). |
| **Workers natifs C++20/CUDA & WASM** | [`GPU/engines/cpu/Makefile`](../../GPU/engines/cpu/Makefile), [`GPU/engines/cuda/Makefile`](../../GPU/engines/cuda/Makefile), [`GPU/docs/BUILD.md`](../../GPU/docs/BUILD.md) | `fibtitan-cpu` (`g++ -std=c++20 -O3 -march=x86-64-v3`/`armv8.2-a`, `0 zmm`, `readelf -d` + `PROTO-04`) ; `fibtitan-cuda` (`nvcc --cudart static` fatbinary `sm_80/86/89/90/120` + `compute_120` ou `remote-build -arch=native`, `check-ptxas-spill` `300/300` `0` spill) ; `make -C GPU build-wasm` (`GOOS=js GOARCH=wasm -trimpath -buildvcs=false -ldflags="-s -w"` → `GPU/build/verifier/`). |

### Promotion entre environnements et signature d'artefacts (état transitoire vs état cible)

- **État transitoire actuel (`[VÉRIFIÉ]`)** : build et qualification exécutés sur le poste local avant commit/tag Git (`v1.1.0`..`v2.0.0`). Aucun registre OCI distant, aucune chaîne de promotion multi-environnements (`dev -> staging -> prod`) et aucune signature cryptographique des binaires ou images OCI livrés (Cosign, provenance SLSA, manifestes SHA-256 signés) ne sont configurés dans le dépôt.
- **État cible en contexte organisationnel** :
  - [À_ENTRER: environnements_cibles_et_registre_artefacts_entreprise_pour_promotion_ci_cd]
  - [ADR_REQUIS: Restauration éventuelle d'une chaîne CI/CD distante reproductible et signature cryptographique des artefacts de livraison (Cosign / provenance SLSA / sommes SHA-256 signées) en complément des portes locales]

---

## 8.3. Planification de capacité (*Capacity Planning*), quotas et analyse des goulots d'étranglement

**Synthèse exécutive.** La capacité de la plateforme est gouvernée par un pré-vol déterministe *fail-closed* ([`CPU/internal/fib/budget.go`](../../CPU/internal/fib/budget.go), [`GPU/internal/sysinfo/plan.go`](../../GPU/internal/sysinfo/plan.go), [`toom.go`](../../GPU/internal/sysinfo/toom.go), [`Colab/internal/budget/budget.go`](../../Colab/internal/budget/budget.go), [`usd.go`](../../Colab/internal/budget/usd.go)) qui rejette tout calcul excédant les marges matérielles (`6 GiB` RAM OS, `35 GiB` disque physique, plafond WDDM `<= 12,5 GiB` VRAM) ou budgétaires (`CU`/`USD`) avant toute allocation.

### Tableau de dimensionnement RAM, VRAM, NVMe et TBW (`[MESURÉ]` vs `[PROJETÉ]`)

Station de référence des mesures `[MESURÉ]` : `Intel Core Ultra 9 275HX` (`63,38 GiB` DDR5 hôte / `50,98 GiB` WSL2), `NVIDIA RTX 5080 Laptop` (`16 303 MiB` GDDR7, `sm_120`, plafond sûr WDDM `~12,0–12,5 GiB`), VHDX `SparseFile` `ext4` ([`GPU/docs/PERFORMANCE.md`](../../GPU/docs/PERFORMANCE.md), [`CPU/docs/PERFORMANCE.md`](../../CPU/docs/PERFORMANCE.md)).

| Jalon / Régime | Moteur & mode | RAM pic | VRAM / Feuille (`B_leaf_GPU`) | Disque transitoire pic | Résiduel (`D-08`) | Durée & statut épistémique |
|---|---|---:|---|---:|---:|---|
| **`F(10B)`** (`fib`) | `CPU/` `v6.0.0` (`-format bin`) | `9,98 GiB` | — (`Fermat FFT < 1 536 MiB`) | `0 o` | `0 o` | `7,37 s` `[MESURÉ]` (`9,54 s` avec attestation 3 voies) |
| **`F(10B)` / `pair(10B)`** | `GPU/` `fibtitan-cuda` (`R2`) | `1,87 GiB` (`2,27 GiB` `pair`) | Feuille `1,50 GiB` (`3 << 26`), couvre `<= ~37,1B` | `0 o` (`100%_RAM`) | `0 o` | `2,03 s` (`2,72 s` `pair`) `[MESURÉ]` |
| **`F(100B)`** (`fib`) | `CPU/` Direct vs Compact (`< 48 GiB`) | `40,51 GiB` Direct / **`28,34 GiB`** Compact | — (`NTT 3×64 5-smooth`) | `0 o` | `0 o` | `104,38 s` Direct / `130,52 s` Compact `[MESURÉ]` |
| **`F(100B)`** (`fib`) | `GPU/` `R3` `ooc-toom-ram` (`Toom-3`) | `21,80 GiB` (couvre `<= ~241B` sur `50,98 GiB`) | Feuille `1,50 GiB` (`peak_vram 12 295 MiB`, `VmHWM 6 406 MiB` validé `--full-leaf`) | `0 o` (`100%_RAM`) | `0 o` | `22,43–23,91 s` `[MESURÉ]` |
| **`F(500B)`** (`fib`) | `GPU/` `R3` OOC disque (`Toom-[4,4]`) | `46,04 GiB` (`0 o` swap) | Feuille `1,50 GiB`, `GPU-Garner` (`19,35 ms`) | **`80,82 GiB`** (trame `40,41 GiB`) | **`0 o`** | **`25 min 33,7 s`** `[MESURÉ]` |
| **`F(1T)`** (`fib`) | `GPU/` `R3` OOC disque (`Toom-[6,5]`, `io_uring_direct`) | `41,96 GiB` (`0 o` swap) | Feuille `1,50 GiB`, `GPU-Garner` (`19,35 ms`) | **`161,64 GiB`** (`+56 o` vs plan ; trame `80,82 GiB`) | **`0 o`** *(VHDX `100,19 %`)* | **`57 min 18,3 s`** mur `<= 60 min` (`60 min 12,4 s` WSL2) `[MESURÉ]` |
| **Profil A** (`F(1,5T)`..`F(2T)`) | `GPU/` `R3` OOC (`C:` `~412 GiB` utiles, marge `35 GiB`) | `<= RAMAvail - 6 GiB` | Feuille `1,50 GiB`, mode `off` | `262,7 GiB` (`1,5T`) · `350,2 GiB` (`2T`) | `0 o` | `41–56 min` (`1,5T..2T` @ `5 Go/s`) `[PROJETÉ]` |
| **Profil A Compact** (`F(2,42T)`) | `GPU/` `R3` OOC (`sb2` / `SB2x2`) | `<= RAMAvail - 6 GiB` | Feuille `1,50 GiB`, `SB2x2` | `342,3 GiB` (`<= 395 GiB` avec ckpt `m=floor(N/2)`) | `0 o` | `> 60 min` local `[PROJETÉ]` |
| **Profil B** (`F(3,21T)`..`F(4,39T)`) | `GPU/` `R3` OOC (NVMe `>= 515 GiB` libres / `>= 1 To` ou VM SSH) | `<= RAMAvail - 6 GiB` | Feuille `1,50..10,00 GiB` selon VRAM (`D-02`) | `605,3 GiB` (`3,21T`) · `592,7–754,3 GiB` (`4T` `sb2`) · `827,9 GiB` (`4,39T`) | `0 o` | `~2,3–5,5 h` local / `<= 60 min` VM NVMe `>= 5 Go/s` `[PROJETÉ]` |

### Calibration multi-GPU (`D-02`), quotas cloud et limites de concurrence

| Ressource / Plateforme | Paramètres vérifiés dans le code | Plafonds & réserves obligatoires | Source dépôt |
|---|---|---|---|
| **Feuilles GPU (`CalibrateGPULeafLimbs`)** | `<= 20 GiB` (RTX 5080/T4) : `1,50 GiB` (`VmHWM ~6 GiB`) ; `<= 28 GiB` (L4 `24 GiB`) : `2,50 GiB` ; `<= 48 GiB` (A100 `40 GiB`) : `4,00 GiB` ; `<= 88 GiB` (A100/H100 `80 GiB`) : `8,00 GiB` ; `> 88 GiB` (G4 `96 GiB`) : `10,00 GiB` (+ paliers C++ `< 8 GiB` `0,25 GiB` et `8–13 GiB` `0,75 GiB`). | Réserve RAM OS `RAMOSMarginBytes = 6 GiB` ; feuille CPU = `45 %` de `RAMAvail / 128` (`10×` hôte vs `4×` `GPU-Garner`) ; `AddressableHeapBytes` `CPU/` = `4 GiB` (32b) / `256 TiB` (64b). | [`GPU/internal/sysinfo/plan.go`](../../GPU/internal/sysinfo/plan.go), [`GPU/docs/PERFORMANCE.md`](../../GPU/docs/PERFORMANCE.md), [`CPU/docs/PORTABILITY.md`](../../CPU/docs/PORTABILITY.md) |
| **Concurrence locale (`CockpitScheduler`)** | `DefaultMaxWorkers = 4`, file FIFO `MaxQueued = 32` ; verrous `engineBuildMu` (`RWMutex`), `heavyLocalSem = 1` (`N > 50M`), `gpuLocalSem = 1`, `colabSem = 1`. | Ordre canonique total sans interblocage prouvé TLA+ (`35 364` états). | [`04-interoperabilite.md`](04-interoperabilite.md) §4.3 |
| **Quotas Google Colab (`--provider colab`)** | Allocation éphémère *best-effort* sans réservation dédiée ; barèmes `RateVersion = "2026-12-23"` (`L4 = 3,09 CU/h`, `A100 = 13,10 CU/h` mesurés ; `T4 = 1,96`, `G4 = 18,0`, `H100 = 25,0`, `CPU = 0,10` estimés non mesurés). | `--max-cu` défaut `10,0` / max `50,0` ; `MaxSyncTimeout = 50 m` (fenêtre proxy `60 m`) ; `DefaultProvisionOverhead = 45 s` ; `N < 2T`. | [`Colab/internal/budget/budget.go`](../../Colab/internal/budget/budget.go) |
| **Quotas VMs GPU SSH (`--provider ssh`)** | Provisionnement et réservation d'accélérateurs gérés hors `FibColab` par l'opérateur chez le fournisseur choisi. | `--max-usd` défaut `5,00` / max `100,0` ; `MaxSSHStepTimeout = 12 h` ; `MaxSSHCampaignTimeout = 24 h` ; `effective_timeout = min(sum(steps), campaign_timeout) + 45 s`. | [`Colab/internal/budget/usd.go`](../../Colab/internal/budget/usd.go) |
| **Capacité & réservations entreprise** | [À_ENTRER: besoins_capacitaires_cibles_nombre_campagnes_mensuelles_et_quotas_gpu_cloud_reserves_en_entreprise] | Absent du dépôt mono-utilisateur | — |

### Analyse des goulots d'étranglement et contre-mesures actives

| Goulot identifié | Cause matérielle ou système | Contre-mesure architecturale vérifiée (`[VÉRIFIÉ]`) |
|---|---|---|
| **Plafond VRAM WDDM (`~12,25 GiB` sur `16 GiB`)** | Réservation noyau graphique Windows sur GPU grand public sous WSL2. | Calibration `B_leaf_GPU = 1,50 GiB`, reconstruction CRT `GPU-Garner` sur GPU (`4×` RAM hôte au lieu de `10×`, `19,35 ms`), garde `0` spill PTX (`300/300`). |
| **Bande passante PCIe & défauts de page hôte** | Coût des transferts hôte↔GPU et initialisation mono-thread des grands tampons. | Double staging épinglé `128 MiB` (`2 × 64 MiB`), seuil `min_gpu_conv_limbs = 65 536`, `HugeU64Vec` aligné `2 MiB` THP + `alloc_zero_par`. |
| **Saturation RAM hôte (`50,98 GiB` WSL2 / `64 GiB`)** | Croissance linéaire de la mémoire sur `F(100B)+`. | NTT Compact `CPU/` (`< 48 GiB` → `28,34 GiB`), solveur `SolveOptimalToomChain` (`min(T_GPU + T_NVMe)`), modes compacts `SB2x2`/`SB3x3`, réserve `6 GiB` (`RAMOSMarginBytes`). |
| **Débit NVMe, usure SSD (TBW) & rétention VHDX** | I/O aléatoires ou séquentiels intenses en `R3` OOC sur `ext4.vhdx` WSL2. | `SlabFile` 3 étages (`O_DIRECT` + `io_uring`), `FALLOC_FL_PUNCH_HOLE` (`4 MiB`), garde `min(statfs(spill), statfs("/mnt/c")) - 35 GiB`, coupe-circuits `--min-nvme-gbs 3.0`, `--max-tbw-gib 2500`, `vhdx_reclaim_ratio >= 0,90` à `t + 5 s` ([`scripts/campaign-win.ps1`](../../scripts/campaign-win.ps1)) et rejet `/mnt/c`/`FAT32`/`drivefs`. |
| **Baisse de fréquence thermique CPU (AVX-512)** | *Downclocking* matériel sur charges vectorielles longues `zmm`. | Interdiction bloquante `0` instruction AVX-512 `zmm` (`CPU/` et `GPU/`), `INV-12`. |
| **Contention multi-cibles & verrous `.exe` Windows** | Accès simultané au GPU local ou recompilation pendant un calcul. | Cloisons Bulkhead `engineBuildMu -> heavyLocalSem -> gpuLocalSem -> colabSem` (`CockpitScheduler.tla`). |

---

## 8.4. Haute disponibilité, mécanismes de bascule, PRA/PCA et ingénierie du chaos

**Synthèse exécutive.** Opérée sur station locale souveraine sans cluster actif/actif multi-zones, la plateforme satisfait ses objectifs de continuité (`QAS-06`, `QAS-07`, `QAS-08`) par une **autonomie hors-ligne absolue (`RTO = 0`, `RPO = 0` sur panne WAN)**, une **cascade de bascules locales déterministes**, une **reprise exacte sur checkpoints OOC signés (`--resume`, objectif `RTO <= 5 min`)** et une **supervision d'arrêt sans orphelin (`CTRL_CLOSE_EVENT < 3 s`)**.

### Mécanismes de bascule et dégradation gracieuse (`[VÉRIFIÉ]`)

| Défaillance / Scénario | Mécanisme de bascule automatique | Impact & garde-fou | Source dépôt |
|---|---|---|---|
| **Panne réseau WAN ou cloud** | Poursuite intégrale sur station locale (`CPU/`, `GPU/`, `Cockpit/` `127.0.0.1`, `titancert-wasm`). | **`RTO = 0`**, **`RPO = 0`** (`QAS-08`) ; `0` dépendance externe. | [`01-contexte-moteurs.md`](01-contexte-moteurs.md) (`QAS-08`) |
| **Quota épuisé / HTTP `503` Colab** | Repli strictement décroissant `--fallback-tier` (`H100 -> G4 -> A100 -> L4 -> T4 -> none`) ou sélection filtrée `--gpu best` + réconciliation `leases.json` (`[?] <endpoint>`). | Ne bascule jamais vers un GPU plus coûteux ; `StopSession` à `3` tentatives (`1 s / 3 s / 7 s`). | [`Colab/internal/budget/budget.go`](../../Colab/internal/budget/budget.go), [`Colab/README.md`](../../Colab/README.md) |
| **Absence de GPU CUDA ou `fibtitan-cuda`** | Cascade `--engine auto` : `inproc` (`N <= 50M`) → `fibtitan-cuda` → `fibtitan-cpu` (re-planification mémoire `E-09`) → arrêt *fail-closed* `ERR_BINARY_MISSING` (`exit 4`). | Continuité fonctionnelle sur CPU C++20 sans perte de parité cryptographique. | [`GPU/docs/PORTABILITY.md`](../../GPU/docs/PORTABILITY.md) |
| **Hôte sans BMI2/ADX ou architecture non ASM** | Sélection par instance dans `CPU/internal/arith` vers `addMulVVW` / `ntt_*Ref` ou build `-tags purego`. | `0` `SIGILL` sur anciens x86-64 ou cibles 32 bits (`linux/386`). | [`CPU/docs/PORTABILITY.md`](../../CPU/docs/PORTABILITY.md) §2.1 |
| **Blocage noyau `io_uring` (`seccomp` / sysctl)** | Chaîne `SlabFile` 3 étages : `io_uring_direct` → `pread_pool_direct` (`O_DIRECT`, `2..4` threads) → `buffered_fadvise`. | Préserve `O_DIRECT` sous filtre `seccomp` cloud ; `io_backend_mode` journalisé dans `doctor` et `DONE`. | [`GPU/docs/PORTABILITY.md`](../../GPU/docs/PORTABILITY.md) |
| **Indisponibilité `FibCockpit` (UI Web)** | Pilotage direct des CLIs `fibcalc`, `fibtitan`, `fibcolab` et vérification autonome via `titancert-wasm`. | Aucun couplage du calcul à l'interface Web (`ADR-008`). | [`Docs/SAD.md`](../SAD.md) §6 |

### Plan de Reprise (PRA) / Plan de Continuité (PCA) aligné sur RPO / RTO

| Scénario de sinistre | Procédure PRA / PCA | RTO / RPO (statut épistémique) | Ancrage |
|---|---|---|---|
| **Interruption d'un calcul OOC de plusieurs heures** (panne secteur, timeout, annulation) | Reprise via `fibtitan calc --resume <ckpt_dir>` ou `resume_checkpoint_id` (`Cockpit/`) sur manifeste signé `fibtitan-ckpt-v1` (`FIBTITAN-CKPT-SIG-V1`, verrou `flock` `.fibtitan.lock`, politiques `off`/`auto`/`half`/`quarter`/`all`). | **`RTO <= 5 min`** `[PROJETÉ]` (`QAS-07`) ; **RPO** = intervalle depuis le dernier checkpoint scellé. | [`01-contexte-moteurs.md`](01-contexte-moteurs.md) (`QAS-07`), [`05-donnees.md`](05-donnees.md) §5.1 |
| **Fermeture brutale Windows / signal OS** (`SIGINT`, `SIGTERM`, `CTRL_CLOSE_EVENT`) | Fermeture `SSEHub` `< 50 ms`, arrêt parallèle `httpSrv.Shutdown` + `sched.Shutdown`, écriture synchrone `CANCELED` dans `history/jobs.jsonl` `< 500 ms`, Nested Job Objects + `wsl_supervisor.py` (`--grace-seconds 5.0` + marge `3 s`), grâce Colab `35 s` + filet `fibcolab stop`. | Cycle d'arrêt **`< 3 s`** `[MESURÉ]` (`QAS-06`) ; **`0` orphelin** (`ProcessSupervision.tla`). | [`01-contexte-moteurs.md`](01-contexte-moteurs.md) (`QAS-06`), [`Cockpit/README.md`](../../Cockpit/README.md) |
| **Coupure locale du flux SSE navigateur** | Reconnexion automatique `fetch()` avec en-tête `Last-Event-ID` sur le tampon circulaire (`256` événements). | Reprise immédiate, **`RPO = 0`** sur les `256` derniers événements (`QAS-05`). | [`04-interoperabilite.md`](04-interoperabilite.md) §4.3 |
| **Perte totale du poste local (sinistre matériel)** | Clonage du dépôt Git, reconstruction des `4` modules (`make build`, `make -C GPU build-cpu build-cuda build-wasm`) et exécution `make check`. Les artefacts locaux (`history/jobs.jsonl`, `certs/`, `exports/` non sauvegardés hors poste) sont perdus sans stratégie de sauvegarde externe (voir [`05-donnees.md`](05-donnees.md) §5.5). | Dépend de la sauvegarde hors-poste externe (sentinelle `À_ENTRER` déjà tracée en [`05-donnees.md`](05-donnees.md) §5.5). | [`05-donnees.md`](05-donnees.md) §5.5 |

[À_VALIDER: Opérations / Commanditaire | Absence de cluster HA actif/actif en régime poste souverain mono-utilisateur ; le PCA/PRA repose sur l'autonomie locale (RTO = 0 hors-ligne), la reprise OOC --resume (RTO <= 5 min) et la reconstruction complète depuis le dépôt Git]

### Scénarios de résilience et ingénierie du chaos

- **Tests de défaillance et d'injection de fautes existants (`[VÉRIFIÉ]`)** :
  - Contrats d'interruption, de corruption de checkpoints et de purge `D-08` sous signal/erreur ([`GPU/contracts/m2_ooc_test.go`](../../GPU/contracts/m2_ooc_test.go)).
  - Fuzzing à états de l'ordonnanceur et de la normalisation des codes d'erreur (`FuzzSchedulerStateMachine`, `FuzzNormalizeExitCode`).
  - Exploration exhaustive des entrelacements de pannes et d'annulations sous `TLA+ TLC 1.8.0` (`CockpitScheduler.tla`, `ProcessSupervision.tla`, `GCController.tla`).
  - **Suite d'injection de `14` mutations contrôlées** ([`formal/scripts/test-mutations.ps1`](../../formal/scripts/test-mutations.ps1) sous `-overlay`, `14/14` fautes détectées sans modifier le dépôt) et témoins négatifs `PROTO-04` (`verify_docs --self-test`, `verify_invariants --self-test`).
- **Lacune identifiée (état cible)** : aucun scénario de chaos matériel de bout en bout (coupure forcée en cours de palier `>= F(1T)`, saturation simulée de `C:` ou exercice PRA `--resume` chronométré grandeur nature) n'est encore consigné.
  - [À_ENTRER: frequence_et_protocole_exercices_pra_resume_et_tests_chaos_materiel_sur_paliers_ge_1T]

---

## 8.5. Portabilité, réversibilité des données et plan de sortie renforcé (`T2_IMPORTANT`)

> **Activation renforcée (`00-gouvernance.md` §0.5)** : bien que la solution soit classée `T2_IMPORTANT`, la présence de tiers externes opt-in (`has_external_saas_or_third_party: true`) impose un plan de portabilité, de réversibilité et de sortie technique et contractuel complet.

**Synthèse exécutive.** L'architecture minimise structurellement le verrouillage fournisseur (*vendor lock-in*) : `100 %` des formats persistés sont ouverts et indépendants de la plateforme, le cœur de calcul ne dépend d'aucune API cloud propriétaire (`0-dep` Go/C++, [`ADR-002`](../adr/README.md#adr-002--politique-zéro-dépendance-tierce-go-et-c-sur-gpu-colab-et-cockpit)), les coûts d'*egress* WAN sont rendus quasi nuls par la vérification par certificats compacts (`<= 6 KiB`), et la sortie de chaque tiers externe est exécutable sans refonte logicielle.

### 8.5.1. Formats ouverts, réversibilité des données et maîtrise des coûts d'*egress*

| Artefact / Donnée | Format ouvert & indépendance plateforme | Volume & coût d'*egress* WAN | Mécanisme de réversibilité vérifié |
|---|---|---|---|
| **Trames binaires `.fibc` / `.lucc`** | Format ouvert `24 + 8L` octets `LittleEndian` explicite (`0 unsafe`, identique en 32/64 bits et big/little-endian, [`CPU/docs/PORTABILITY.md`](../../CPU/docs/PORTABILITY.md) §3). | **Zéro *egress* WAN par défaut** (`D-08` : une trame `F(500B)` de `40,41 GiB` ou `F(1T)` de `80,82 GiB` n'est jamais transférée sur le réseau ; opt-in borné `--max-pull-bytes 64 MiB`). | Relecture streaming $O(1)$ RAM par `fibcalc`, `fibtitan` ou `titancert-wasm` hors-ligne. |
| **Attestations `TitanCert v1/v1.1/v1.2`** | JSON UTF-8 canonique auto-descriptif (`37` champs stricts, SHA-256, Merkle RFC 6962, Ed25519 RFC 8032). | **`<= 4 096 o`** (`fib`/`lucas`) / **`<= 6 144 o`** (`pair`) par calcul → coût d'*egress* cloud **négligeable (`~0 USD`)**. | Autonome, archivable et vérifiable indéfiniment hors-ligne sans moteur de calcul (`titancert-wasm`). |
| **Historique `history/jobs.jsonl` & rapports** | JSONL UTF-8 (`jobs.jsonl`), JSON (`fibtitan-campaign-v1`, `leases.json`) et export **CSV RFC 4180** (`17` colonnes, neutralisé CWE-1236 via `GET /api/v1/history`). | `0 o` cloud (strictement local sous `*os.Root`). | Export direct JSON/CSV vers tout outil analytique tiers sans schéma propriétaire. |
| **Checkpoints OOC (`fibtitan-ckpt-v1`)** | Manifeste JSON signé + trames binaires `"FIBC"` v1 (`state_a.fibc`, `state_b.fibc`). | `0 o` cloud par défaut (purgé en fin d'exécution `D-08`). | Portable entre tout hôte Linux `x86_64`/`aarch64` exécutant la même version de `fibtitan`. |

### 8.5.2. Matrice de portabilité multi-OS, multi-architectures et multi-accélérateurs (`[VÉRIFIÉ]`)

| Cible OS / Matériel | `CPU/` (*FibCalc*) | `GPU/` (*FibTitan*) | `Colab/` (*FibColab*) | `Cockpit/` (*FibCockpit*) | Preuve mécanique dans le dépôt |
|---|---|---|---|---|---|
| **Linux `x86_64` (`amd64`)** | Complet (`31` noyaux ASM + PGO + Docker) | Complet (`fibtitan`, `fibtitan-cpu` `x86-64-v3`, `fibtitan-cuda` `sm_80..sm_120`, `io_uring`) | Complet (`colab` & `ssh` natifs) | Complet (Go + SPA `embed_web` si Node `>= 22` + `pnpm`) | [`scripts/check.sh`](../../scripts/check.sh), [`CPU/docs/PORTABILITY.md`](../../CPU/docs/PORTABILITY.md), [`GPU/docs/PORTABILITY.md`](../../GPU/docs/PORTABILITY.md) |
| **Linux `aarch64` (`arm64`)** | Complet (`30` noyaux ASM ARMv8 + Docker multi-arch) | Orchestrateur Go + `fibtitan-cpu` (`armv8.2-a`, `ARMv8.2 +crypto`) *(hôte CUDA cible `x86_64`)* | Complet CPU (`--provider ssh` cross-build `linux/arm64`, `build-linux-arm64` ; refus *fail-closed* CUDA `ErrCUDAAarch64Unsupported`) | Complet (Go stdlib `0-dep`) | `GOOS=linux GOARCH=arm64 go build`, [`GPU/docs/PORTABILITY.md`](../../GPU/docs/PORTABILITY.md), [`Colab/docs/ARCH.md`](../../Colab/docs/ARCH.md) |
| **Windows 11 `amd64` (+ WSL2)** | Complet natif (`31` ASM, PGO) | Natif `R0`/`R1`/`verify`/`plan`/`doctor` ; `R2`/`R3` via WSL2 `ext4` | Complet via pont `wsl.exe` sans shell (`colab`) ou `ssh` natif | Complet (`cockpit.exe -tags embed_web`, `Playwright 10/10`) | [`scripts/check.ps1`](../../scripts/check.ps1) |
| **Windows `arm64`** | Cross-build complet (`30` ASM ARMv8) | Cross-build Go `R0`/`R1` | Cross-build Go `0-dep` | Cross-build Go `0-dep` | `GOOS=windows GOARCH=arm64 go build` ([`CPU/docs/BUILD.md`](../../CPU/docs/BUILD.md)) |
| **macOS `amd64` / `arm64`** | Complet (`make build-all`, ASM + `unix.SysctlUint64`) | Support partiel (`R0`/`R1`/`verify`, pas de workers Linux ni `/proc/meminfo`) | Hors cible principale (`colab` CLI WSL/Linux) | Hors cible principale | `GOOS=darwin go build/vet` ([`CPU/docs/PORTABILITY.md`](../../CPU/docs/PORTABILITY.md), [`GPU/docs/PORTABILITY.md`](../../GPU/docs/PORTABILITY.md)) |
| **Linux `386` (32-bit) & `-tags purego`** | Complet (`[]uint64` unifié, `purego`, `4 GiB` max) | Hors cible OOC 64-bit | Hors cible | Hors cible | `GOOS=linux GOARCH=386 go build`, `-tags purego -race` |
| **Navigateur `wasm32` (tout OS)** | Vérification `TitanCert` interopérable | `titancert.wasm` + `GPU/web/verifier/` (`0` CDN, `0` backend) | Vérification des certificats distants | Chargement local sans serveur | `scripts/test-wasm-verifier.{ps1,sh}` (`Playwright 5/5`) |

### 8.5.3. Plan de sortie technique et contractuel par tiers externe (Matrice d'exit)

| Tiers / Dépendance externe | Scénario de déclenchement de sortie | Procédure de sortie technique exécutable | Délai / Effort technique estimé (`[VÉRIFIÉ]` / `[PROJETÉ]`) | Volet contractuel & gouvernance |
|---|---|---|---|---|
| **Google Colab** (`--provider colab`, `google-colab-cli`, Google Cloud ADC) | Hausse tarifaire `CU/h`, rupture API `google-colab-cli`, panne prolongée ou exigence de résidence géographique stricte. | 1. Exécuter `fibcolab stop --all` et `fibcolab stop --orphans` (`0 CU`, purge `leases.json`). 2. Révoquer les jetons ADC locaux (`gcloud auth application-default revoke`). 3. Basculer sans aucune retouche de code vers `--provider ssh` (VM GPU souveraine) ou le calcul local `100 %` hors-ligne. | **Immédiat (`0` donnée persistante sur Colab grâce à `D-08` et au rejet de Google Drive `fuse.drivefs`)** `[VÉRIFIÉ]` | [À_ENTRER: conditions_contractuelles_resiliation_abonnement_google_colab_et_preavis_si_compte_entreprise] |
| **Fournisseurs de VMs GPU NVMe** (`--provider ssh` : Lambda, RunPod, Vast, AWS, GCP, etc.) | Fin de campagne Profil B, arbitrage tarifaire `USD/h` ou retrait d'un hébergeur. | 1. Rapatrier `campaign_report.json` et `TitanCert` (`<= 6 KiB`). 2. Vérifier `remote_purged=true` (`/dev/shm` + `--remote-work-dir` purgés par `D-08`). 3. **Arrêter / résilier manuellement la VM dans la console du fournisseur** (`teardown_notice` — `0` couplage API cloud) et révoquer la clé SSH dédiée. 4. Rediriger `--ssh-host` vers tout nouvel hôte Linux `x86_64`/`aarch64`. | **Immédiat (`0` couplage API fournisseur ; portable sur tout hôte Linux SSH)** `[VÉRIFIÉ]` | [À_ENTRER: clauses_contractuelles_sortie_effacement_et_preavis_fournisseurs_vm_gpu_ssh_agrees] |
| **Hébergement Git & registres de *build*** (GitHub, `proxy.golang.org`, `npm`, `gcr.io`, Releases `Z3`/`TLC`) | Indisponibilité d'un registre public, politique *air-gapped* ou migration de forge. | 1. Miroir Git complet (incluant `default.pgo`, `38` vecteurs dorés et `formal/`). 2. Miroir local du cache `GOPATH/pkg/mod` (`3` deps `CPU/` + outils `tools.env`), du `pnpm store` (`Cockpit/web/`) et des archives `Z3 5.4.1` / `tla2tools.jar 1.8.0` vérifiées par SHA-256 (`formal/tools.env`). 3. Reconstruction de [`CPU/Dockerfile`](../../CPU/Dockerfile) sur registre OCI interne ou livraison binaire statique directe sans conteneur. | **`0` impact sur les binaires déjà compilés (`100 %` hors-ligne)** ; reconduction de la chaîne de build reproductible via miroirs locaux `[VÉRIFIÉ]` | Couvert par licences open source Apache-2.0 / BSD-3-Clause / MIT ([`LICENSE`](../../LICENSE), [`NOTICE`](../../NOTICE)) |
| **Plateforme Windows 11 + WSL2** | Migration vers une station ou un serveur Linux nu (`x86_64`/`aarch64`). | Compilation et exécution natives de `fibcalc`, `fibtitan`, `fibtitan-cpu`, `fibtitan-cuda`, `fibcolab` et `cockpit` sous Linux sans `wsl.exe` ni VHDX `SparseFile` (`scripts/check.sh`). | **Direct (`0` réécriture applicative)** `[VÉRIFIÉ]` | Sans objet (OS standard) |
| **Modèles d'IA (runtime vs ingénierie)** | Changement de politique IA ou de fournisseur d'assistant de développement. | **Runtime** : **Non applicable** (`has_cognitive_components: false`, [`06-cognitif-agentique.md`](06-cognitif-agentique.md)). **Ingénierie AI-DLC** : les `3` skills `.agents/skills/verify-formal-*/SKILL.md` orchestrent des scripts locaux autonomes (`make check`, `make verify-formal`), pleinement exploitables sans assistant IA. | **Immédiat (`0` couplage runtime ou build)** `[VÉRIFIÉ]` | Traité en [`06-cognitif-agentique.md`](06-cognitif-agentique.md) §6.4 |

[À_VALIDER: Gouvernance / Achats / Juridique | Le plan de sortie technique démontre une réversibilité immédiate sans verrouillage propriétaire ni frais d'egress significatifs ; les clauses contractuelles de préavis, de destruction certifiée et de réversibilité des comptes cloud payants restent à formaliser si la plateforme est opérée en entreprise]

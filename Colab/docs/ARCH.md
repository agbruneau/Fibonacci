# Architecture de `FibColab` (`Colab/` — v1.0.0)

> **Module Go** : `github.com/agbruneau/Fib/Colab` (`go 1.26.1`, `0` dépendance tierce Go, `0` `go.sum`, `0` `unsafe`, `0` import croisé vers `CPU/`, `GPU/` ou `Cockpit/`).
> **Références liées** : [`README.md`](../README.md) · [`CONTRACTS.md`](CONTRACTS.md) · [`OPERATIONS.md`](OPERATIONS.md) · [`SECURITY.md`](SECURITY.md) · [`TESTING.md`](TESTING.md) · [`CHANGELOG.md`](../CHANGELOG.md) · [`Docs/SAD.md`](../../Docs/SAD.md) · [`CPU/docs/ARCH.md`](../../CPU/docs/ARCH.md) · [`GPU/docs/ARCH.md`](../../GPU/docs/ARCH.md).

---

## 1. Vue d'ensemble et principes directeurs

`FibColab` (`fibcolab`) est l'orchestrateur cloud à la demande en boîte noire du monorepo `Fib`. Il pilote les binaires compilés de `CPU/` (`fibcalc` v6.0.0) et de `GPU/` (`fibtitan`, `fibtitan-cpu`, `fibtitan-cuda`) sur deux transports distants sans aucun couplage Go avec les moteurs :

- **`--provider colab`** (défaut) : VM Google Colab éphémère Ubuntu (`T4`, `L4`, `A100`, `G4`, `H100`, `CPU`, plafond `--timeout <= 50m`, `N < 2T`) via `google-colab-cli >= 0.8.1` (ADC `4` scopes).
- **`--provider ssh`** : VM GPU NVMe distante (`x86_64` ou `aarch64`, Profil B `>= 1 To`, `--timeout <= 12h` par calcul/palier, `--campaign-timeout <= 24h`) via OpenSSH durci (`0` dépendance Go tierce).

Toutes les opérations hors-ligne (`auth-check`, `plan`, `campaign --dry-run`, `session status|url|stop`, `stop`, `version`, `help`) ainsi que `100 %` des tests et portes qualité consomment **`0 CU / 0 USD`**.

---

## 2. Clean Architecture et bijection DAG (`9/10/5`)

Le graphe d'imports interne est verrouillé de manière bijective (arêtes autorisées, arêtes mortes, paquets non classés et cycles) par [`internal/arch_test.go`](../internal/arch_test.go) : **`9` paquets Go** (`8` production + `1` test `internal`), **`10` arêtes dirigées exactes** et **`5` feuilles pures zéro-import interne**.

```mermaid
flowchart TB
    CMD["cmd/fibcolab (Point d'entrée CLI, signaux OS)"]
    CLI["internal/cli (Parseur manuel, validation, formatage)"]
    ORCH["internal/orchestrator (Workflows, SessionLease, exitnorm)"]

    BUD["internal/budget (Feuille : CU/h, USD/h, timeouts)"]
    BND["internal/bundle (Feuille : cross-build linux/amd64 et arm64, engines.tar.gz)"]
    CCLI["internal/colabcli (Feuille : WSLClient, SSHClient, LeaseStore, remote_agent.py)"]
    PRB["internal/remoteprobe (Feuille : Q128 ExactBitlen/Lucas, plan R0..R3, sonde VM)"]
    REP["internal/report (Feuille : JSON fibcolab-v1, uint64 string, écriture atomique)"]

    CMD --> CLI
    CLI --> BUD
    CLI --> ORCH
    CLI --> PRB
    CLI --> REP

    ORCH --> BUD
    ORCH --> BND
    ORCH --> CCLI
    ORCH --> PRB
    ORCH --> REP
```

| Package | Rôle principal | Dépendances internes |
|---|---|---|
| [`cmd/fibcolab`](../cmd/fibcolab/main.go) | Point d'entrée CLI (`signal.NotifyContext` `SIGINT`/`SIGTERM` -> `cli.Run`) | `internal/cli` |
| [`internal/cli`](../internal/cli/run.go) | Parseur manuel sans `flag`, matrice de flags par sous-commande, dispatch, rendu texte/JSON, codes `ARC-07` | `budget`, `orchestrator`, `remoteprobe`, `report` |
| [`internal/orchestrator`](../internal/orchestrator/orchestrator.go) | Workflows (`auth-check`, `plan`, `probe`, `run`, `cross-verify`, `campaign`, `session`, `stop`), `SessionLease`, Ed25519 `/dev/shm`, `exitnorm` | `budget`, `bundle`, `colabcli`, `remoteprobe`, `report` |
| [`internal/budget`](../internal/budget/budget.go) | Garde FinOps `CU/h` ([`budget.go`](../internal/budget/budget.go)) et `USD/h` ([`usd.go`](../internal/budget/usd.go)), barèmes `RateVersion = "2026-12-23"`, `--gpu best`, repli décroissant, plafonds `max(timeout, ttl)` | *(feuille pure)* |
| [`internal/bundle`](../internal/bundle/bundle.go) | Localisation `CPU/`/`GPU/`, cross-build parallèle `linux/{amd64,arm64}` (`-ldflags="-s -w"`), archive déterministe `engines.tar.gz`, binaires hôtes natifs | *(feuille pure)* |
| [`internal/colabcli`](../internal/colabcli/client.go) | Interface `Client`, `WSLClient` (`google-colab-cli`), `SSHClient` (OpenSSH durci), `FakeClient` (`0 CU`), `LeaseStore` (`leases.json`), [`embedded/remote_agent.py`](../internal/colabcli/embedded/remote_agent.py) | *(feuille pure)* |
| [`internal/remoteprobe`](../internal/remoteprobe/probe.go) | `ExactBitlen` / `ExactBitlenLucas` Q128 (`0 float64`), planification hors-ligne `R0..R3` (`fib`/`lucas`/`pair`), validation toolchain/FS/`io_backend_mode` | *(feuille pure)* |
| [`internal/report`](../internal/report/report.go) | Schémas JSON `fibcolab-v1` (tous les `uint64` sérialisés en chaînes `,string`), rangs de preuve `SEC-COL-06`, comparaison `CPU` vs `GPU`, `WriteBytesAtomic` | *(feuille pure)* |
| `internal` | Tests transversaux : bijection DAG ([`arch_test.go`](../internal/arch_test.go)) et invariants de dépôt ([`invariants_test.go`](../internal/invariants_test.go)) | *(tests uniquement)* |

---

## 3. Cycle de vie `SessionLease` et garanties de libération

Toute exécution payante (`probe`, `run`, `cross-verify`, `campaign`, `session up`) passe par un bail [`SessionLease`](../internal/orchestrator/lease.go) persisté dans `leases.json` **avant** le calcul et libéré en `defer` même sur erreur, `--timeout` ou signal OS (`SIGINT`/`SIGTERM`/`CTRL_BREAK_EVENT`).

```mermaid
sequenceDiagram
    participant Op as Opérateur / Cockpit
    participant Orch as Orchestrator + SessionLease
    participant Store as LeaseStore (leases.json)
    participant Tr as WSLClient / SSHClient
    participant VM as VM Colab ou SSH + remote_agent.py

    Op->>Orch: run / cross-verify / campaign (opt-in CU ou USD)
    Orch->>Orch: Contrôle FinOps max(timeout, ttl) + plan pré-vol
    Orch->>Tr: NewSession / probeWorkDir + uname -m
    Tr->>VM: Provisionne ou connecte (0 shell)
    Orch->>Store: Upsert(LeaseRecord + RunID + RemoteTmpDir + RemoteShmDir)
    Orch->>VM: Upload binaires (cache SHA-256) + write_secret (/dev/shm 0600)
    Orch->>VM: Exécution fibcalc / fibtitan + rapatriement TitanCert (<= 4-6 KiB)
    Orch->>Orch: Vérification locale Ed25519 + (N, Sequence) + CompareCerts
    Note over Orch,VM: defer SessionLease.Release() — budget total <= 30s (< 35s ColabGracePeriod)
    Orch->>VM: 1. purgeOnRelease (sous-contexte <= 8s : shred /dev/shm + spill D-08)
    opt --export-notebook actif
        Orch->>Tr: 2. ExportLog (sous-contexte <= 5s)
    end
    opt !KeepSession
        Orch->>Tr: 3. stopOnRelease (sous-contexte dédié >= 15s, retries 1s/3s/7s)
        Tr->>VM: StopSession (colab stop ou purge SSH)
        Orch->>Store: Remove(lease) uniquement si arrêt/purge confirmé
    end
    Orch-->>Op: Rapport JSON fibcolab-v1 + artefacts atomiques (+ teardown_notice SSH)
```

- **Isolation des sous-contextes dans `Release()`** : un dépassement de délai de la purge (`<= 8s`) ou de l'export notebook (`<= 5s`) ne consomme jamais le budget réservé à `stopOnRelease` (`>= 15s`). Le cycle complet reste borné à `<= 30s`, en dessous de la fenêtre `ColabGracePeriod = 35s` modélisée dans [`formal/tla/ProcessSupervision.tla`](../../formal/tla/ProcessSupervision.tla).
- **Anti-orphelins et verrouillage `leases.json`** : `LeaseStore` enregistre `SessionName`, `Endpoint`, `Provider`, `RunID`, `RemoteTmpDir` et `RemoteShmDir` sous verrou inter-processus (`flock` sur Unix, lockfile `O_CREATE|O_EXCL` avec récupération stale sur Windows). En cas d'échec proxy (`503`/timeout) ou d'arrêt brutal, `reconcileFailedAssign` et `fibcolab stop --orphans` identifient et libèrent les runtimes `[?] <endpoint>`.

---

## 4. Déploiement boîte noire `linux/amd64` et `linux/arm64`

[`internal/bundle`](../internal/bundle/bundle.go) compile localement (`0 CU / 0 USD`) les moteurs de `CPU/` et `GPU/` sans import Go partagé :

1. **Détection d'architecture distante** : la sonde `uname -m` mappe `x86_64`/`amd64` -> `linux/amd64` et `aarch64`/`arm64` -> `linux/arm64` (`GoArchFromUname`).
2. **Cross-build léger et reproductible** : `CGO_ENABLED=0` avec `-trimpath` et `-ldflags="-s -w"` (réduction ~30 % de la charge WAN), résolution automatique d'un binaire Go `>= 1.26.1` (`opts.GoBin` honoré), et validation fraîcheur/architecture pour `ReusePrebuilt` sur les binaires hôtes natifs compilés en parallèle.
3. **Cache distant par empreinte indépendante** : chaque binaire (`fibcalc`, `fibtitan`) est déposé dans un chemin indexé par son propre SHA-256 et les workers natifs C++20/CUDA compilés sur la VM sont indexés par `EnginesSHA256`, évitant de recompiler CUDA (~45–60 s) entre `run --mode gpu` et `cross-verify` sur une même session.
4. **Règle `aarch64` / CUDA** : le worker `fibtitan-cpu` compile nativement sur `x86_64` (`-march=x86-64-v3`) et `aarch64` (`-march=armv8.2-a`) avec `readelf` obligatoire ; CUDA sur `aarch64` est refusé en mode *fail-closed* (`ErrCUDAAarch64Unsupported`), déclenchant `--fallback-cpu` si demandé.

---

## 5. Architecture double transport et agent distant

- **`WSLClient` (`--provider colab`)** ([`internal/colabcli/wsl_client.go`](../internal/colabcli/wsl_client.go)) : exécute `google-colab-cli >= 0.8.1` directement sous Linux ou via `wsl.exe -e` sous Windows (`0` shell, `WSL_UTF8=1`, propagation `WSLENV` des variables `COLAB_CLI_*`). Vérifie la version minimale (`CheckMinColabVersion`), n'envoie jamais `--high-mem` aux GPU à forme unique (`H100`, `G4`, `L4`), et classifie strictement les erreurs CLI sans faux positif `ErrSessionNotFound`.
- **`SSHClient` (`--provider ssh`)** ([`internal/colabcli/ssh_client.go`](../internal/colabcli/ssh_client.go)) : exécute le client OpenSSH système sans shell (`-F none`, options durcies, `net.JoinHostPort` compatible IPv6) et amorce l'agent distant sur `stdin` par `/usr/bin/python3 -I -c <bootstrap>` (flux longueur-préfixé borné). `StopSession` résout les chemins distants depuis `LeaseStore` et échoue si `resp.RC != 0 || resp.Residual != 0`.
- **Agent Python stdlib embarqué (`remote_agent.py`)** ([`internal/colabcli/embedded/remote_agent.py`](../internal/colabcli/embedded/remote_agent.py)) : embarqué via `//go:embed`, `0` dépendance `pip`, compatible Python 3 sur Colab (`ipykernel.iostream.OutStream` sans `.buffer`) et Linux. Expose `probe` (incluant `io_backend_mode` via `O_DIRECT` + `/proc/sys/kernel/io_uring_disabled` et `/proc/mounts`), `exec`, `write_secret`, `upload_stream`, `download_stream` et `purge`, encadrés par sentinelles dédiées avec nonce optionnel.

---

## 6. Contrats de sortie (`ARC-07`, `error_code`, JSON `fibcolab-v1`)

- **Codes de sortie `ARC-07`** ([`internal/orchestrator/exitnorm.go`](../internal/orchestrator/exitnorm.go)) : `0` (`ExitOK`), `2` (`ExitUsage` : syntaxe, consentement, budget, bornes), `3` (`ExitVerifyFail` : échec cryptographique/comparaison/self-test), `4` (`ExitRuntimeIO` : auth, quota, RAM/disque, toolchain, transport), `5` (`ExitTimeout` : expiration `--timeout` ou signal OS).
- **Taxonomie `13` `error_code`** : `OK`, `ERR_USAGE`, `ERR_VERIFY_FAILED`, `ERR_BINARY_MISSING`, `ERR_PREFLIGHT_RAM`, `ERR_PREFLIGHT_DISK`, `ERR_AUTH_COLAB`, `ERR_QUOTA_COLAB`, `ERR_UNMEASURED_RANGE`, `ERR_TOOLCHAIN_MISSING`, `ERR_RUNTIME_IO`, `ERR_TIMEOUT`, `ERR_CANCELED`.
- **Stabilité JSON `fibcolab-v1`** ([`internal/report/report.go`](../internal/report/report.go)) : tous les entiers `uint64` des rapports sont encodés en chaînes (`json:",string"`), les `float64` non finis (`NaN`/`Inf`) sont rejetés par `MarshalCanonicalJSON`, et les sorties fichiers (`--cert-out`, `--report-out`, `--out-dir`) utilisent `WriteBytesAtomic` (`0600` + `Sync` + `Rename` + `fsync` du répertoire parent sous POSIX).

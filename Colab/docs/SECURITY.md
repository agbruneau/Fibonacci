# Sécurité et modèle de menace — `FibColab` (`Colab/` — v1.0.0)

> **Module Go** : `github.com/agbruneau/Fib/Colab` (`0` dépendance tierce Go, `0` `go.sum`, `0` `unsafe`, `0` shell, politique `0 CU / 0 USD` par défaut).
> **Références liées** : [`README.md`](../README.md) · [`ARCH.md`](ARCH.md) · [`CONTRACTS.md`](CONTRACTS.md) · [`OPERATIONS.md`](OPERATIONS.md) · [`TESTING.md`](TESTING.md) · [`Docs/QUALITY_PILLARS.md`](../../Docs/QUALITY_PILLARS.md).

---

## 1. Frontières de confiance et modèle de menace

`FibColab` franchit quatre frontières de confiance distinctes :

| Frontière | Actifs protégés | Menaces principales | Mesures déterministes v1.0.0 |
|---|---|---|---|
| **F1 — Poste local & CLI** | Budgets `CU`/`USD`, clés SSH privées (`0600`), registre `leases.json`, rapports locaux | Dépense involontaire, injection d'options ou de chemins, race inter-processus sur `leases.json`, troncature JS `> 2^53-1` | Double consentement explicite (`--yes-spend-cu`/`--yes-spend-usd`), matrice stricte de flags par sous-commande, `SEC-EXEC-01` (`0` shell), verrouillage fichier sur `leases.json`, `uint64` en chaînes JSON |
| **F2 — Pont Windows <-> WSL2 (`wsl.exe`)** | Isolation d'exécution et intégrité des réponses `google-colab-cli` | Injection shell `cmd.exe`/`bash -c`, perte d'encodage UTF-8, abandon silencieux de `StopSession` sur faux positif | Appels directs `wsl.exe -e` (`0` shell), `WSL_UTF8=1`, validation `AuthMode`/`ConfigPath`/`session`, `ClassifyCLIError` durci sans faux positif `"not found"`/`"404"` |
| **F3 — Transport distant (`Colab` / OpenSSH)** | Hôtes SSH, clés, bande passante WAN, facturation horaire | MITM SSH, forwarding non sollicité, injection d'argument `-`, téléchargement massif non borné | Options OpenSSH durcies (`StrictHostKeyChecking=yes`, `ClearAllForwardings=yes`, `PermitLocalCommand=no`, `--`), validation regex stricte, `--max-pull-bytes` (`64 MiB` défaut) |
| **F4 — VM distante non fiable & `/dev/shm`** | Graine Ed25519 éphémère, intégrité des résultats `F(N)`/`L(N)`, espace disque `D-08` | Substitution de `(N, Sequence)`, fuite de graine sur disque, attaque symlink TOCTOU, processus orphelin après coupure | Signature en `/dev/shm/<run_id>/<file>` (`dir_fd` + `O_NOFOLLOW` `0600`) + `shred_file` `64 KiB`, vérification locale Ed25519 + `(N, Sequence)` + staging atomique, `killpg` sur signal/timeout |

---

## 2. Invariants de sécurité normatifs

| Invariant | Exigence verrouillée | Implantation et garde mécanique |
|---|---|---|
| **`SEC-COL-01`** | **`0 CU` par défaut et garde FinOps Colab *fail-closed*** : `--yes-spend-cu` obligatoire, `--max-cu` dans `(0, 50.0]` (défaut `10.0`), barèmes mesurés `RateVersion = "2026-12-23"` (`L4 = 3.09`, `A100 = 13.10`), rejet des tiers non mesurés (`T4`, `G4`, `H100`, `none`) sans `--burn-rate >= 0.001` ni `--allow-unmeasured`, rejet de `BurnRateOverride > 0` sur `--gpu best`, évaluation de `max(timeout, ttl)` lorsque `--keep-session` est actif, comparaison rationnelle exacte (`big.Rat`) et protection contre tout débordement `int64` sur `time.Duration` (`ProvisionOverhead <= 15m`, défaut `45s`). | [`internal/budget/budget.go`](../internal/budget/budget.go), [`scripts/verify_invariants.go`](../../scripts/verify_invariants.go) (`ZeroCUAutomatedGates`), [`scripts/verify_docs.go`](../../scripts/verify_docs.go) (Règle 2) |
| **`SEC-COL-02`** | **Libération garantie sans fuite de VM** : `SessionLease.Release()` isole `purge <= 8s`, `ExportLog <= 5s` et réserve `>= 15s` exclusivement à `stopOnRelease` (`<= 30s` total `< 35s`). `StopSession` retente (`1s`/`3s`/`7s`) et ne supprime jamais un bail tant que l'arrêt ou la purge distante échoue (`resp.RC != 0 \|\| resp.Residual != 0` en SSH). | [`internal/orchestrator/lease.go`](../internal/orchestrator/lease.go), [`internal/colabcli/leases.go`](../internal/colabcli/leases.go), [`internal/colabcli/ssh_client.go`](../internal/colabcli/ssh_client.go) |
| **`SEC-COL-03`** | **Validation stricte des identifiants et chemins** : noms de session (`^[a-z0-9][a-z0-9-]{1,30}$`), cibles `stop`, hôtes/utilisateurs SSH sans préfixe `-` ni caractères de contrôle/`%`/`"`/`'`, `ValidateRemoteWorkDir` (`path.Clean`, rejet de `.`/`..` et de tous les préfixes système ou Google Drive : `/tmp`, `/dev`, `/etc`, `/usr`, `/root`, `/home`, `/proc`, `/sys`, `/boot`, `/bin`, `/sbin`, `/lib`, `/run`, `/content/drive`, `/mnt/g`). | [`internal/cli/parse.go`](../internal/cli/parse.go), [`internal/colabcli/ssh_client.go`](../internal/colabcli/ssh_client.go) |
| **`SEC-COL-04`** | **Hygiène système de fichiers et purge `D-08`** : rejet des FS interdits (`vfat`, `msdos`, `fat32`, `fuse`, `fuseblk`, `fuse.*`, `drivefs`, plus `tmpfs`/`ramfs` pour `work_dir`) lus depuis `/proc/mounts`, garde de frontière de segment sur `/mnt/g` et `/content/drive` (autorisant `/mnt/gpu-nvme/...`), marges obligatoires `35 GiB` disque et `6 GiB` RAM OS, `0 o` résiduel après purge. | [`internal/remoteprobe/probe.go`](../internal/remoteprobe/probe.go), [`internal/colabcli/embedded/remote_agent.py`](../internal/colabcli/embedded/remote_agent.py) |
| **`SEC-COL-05`** | **Plafonds temporels et échelle Colab** : `--timeout` et `--ttl` bornés à `(0, 50m]` (marge `10m` avant le proxy Colab `60m`) et `N < 2T` sur runtimes Colab standards. | [`internal/budget/budget.go`](../internal/budget/budget.go), [`internal/remoteprobe/probe.go`](../internal/remoteprobe/probe.go) |
| **`SEC-COL-06`** | **Preuves cryptographiques honnêtes et vérification locale** : statuts ordonnés `LOCAL_FIBC_VERIFIED_END_TO_END` (3) > `REMOTE_DUAL_ENGINE_AGREEMENT` (2) > `REMOTE_CERT_CONSISTENT` (1) > `NONE` (0) ; re-vérification locale Ed25519 obligatoire (`--require-ed25519`), contrôle explicite `(cert.N == expectedN, effectiveSeq == expectedSeq)`, staging temporaire avant publication atomique `0600` (`--cert-out`, `--report-out`, `--pull-fibc`), borne `MaxCertBytes = 64 KiB` et `DefaultMaxPullBytes = 64 MiB`. | [`internal/report/report.go`](../internal/report/report.go), [`internal/orchestrator/run.go`](../internal/orchestrator/run.go), [`internal/orchestrator/crossverify.go`](../internal/orchestrator/crossverify.go) |
| **`SEC-EXEC-01`** | **Exécution zéro-shell et mémoire sûre** : interdiction AST de `sh -c`, `bash -c`/`-lc`, `cmd /c`, `powershell -Command`, `os.StartProcess`, `syscall.Exec`, `exec.Cmd{}` littéral, `unsafe` et de toute dépendance tierce Go. | [`internal/invariants_test.go`](../internal/invariants_test.go) (`NoShellInjection`, `NoUnsafeImports`, `ZeroThirdPartyDeps`) |
| **`SEC-P5-01`** | **Garde FinOps `USD/h` *fail-closed* (`--provider ssh`)** : `--yes-spend-usd` obligatoire, `--hourly-rate-usd >= 0.001`, `--max-usd` dans `(0, 100.0]` (défaut `5.00`), `--timeout <= 12h` par calcul/palier, `--campaign-timeout <= 24h`, budget évalué sur `max(timeout, ttl)` avec `--keep-session` et `min(sum(step_timeouts), campaign_timeout)` en campagne. | [`internal/budget/usd.go`](../internal/budget/usd.go), [`internal/orchestrator/campaign.go`](../internal/orchestrator/campaign.go) |

---

## 3. Durcissement du transport OpenSSH (`--provider ssh`)

`SSHClient` ([`internal/colabcli/ssh_client.go`](../internal/colabcli/ssh_client.go)) construit un tableau `argv` strictement borné sans interpolation shell et injecte systématiquement les options OpenSSH suivantes avant `--` :

- `-F none` (ignore `~/.ssh/config` et toute directive `ProxyCommand` ou `LocalCommand` héritée)
- `-T` (aucun PTY distant)
- `-o BatchMode=yes` (refus immédiat de toute invite interactive)
- `-o StrictHostKeyChecking=yes` (+ `-o UserKnownHostsFile=<path>` et `-o GlobalKnownHostsFile=none` lorsque `--ssh-known-hosts` est fourni)
- `-o IdentitiesOnly=yes` (seule la clé `--ssh-key` vérifiée `0600` est utilisée)
- `-o ForwardAgent=no`, `-o ForwardX11=no`, `-o ClearAllForwardings=yes`, `-o PermitLocalCommand=no`
- `-o ControlMaster=no`, `-o ControlPath=none` (aucun multiplexage persistant non maîtrisé)
- `-o ConnectTimeout=15`, `-o ServerAliveInterval=30`, `-o ServerAliveCountMax=3`, `-o LogLevel=ERROR`

Les hôtes IPv6 sont formatés via `net.JoinHostPort`, les identifiants de zone (`%`) sont rejetés et les chemins contenant `%`, `"` ou `'` sont refusés.

---

## 4. Durcissement de `embedded/remote_agent.py`

L'agent distant ([`internal/colabcli/embedded/remote_agent.py`](../internal/colabcli/embedded/remote_agent.py)) est exécuté en mode isolé (`/usr/bin/python3 -I`) et applique les contrôles suivants :

1. **Secrets Ed25519 confinés en RAM (`/dev/shm`)** : `op_write_secret` exige strictement `/dev/shm/<run_id>/<filename>` (`RUN_ID_RE`), ouvre le répertoire parent via `O_RDONLY | O_DIRECTORY | O_NOFOLLOW`, vérifie `st_uid == os.getuid()`, crée le fichier en mode `0600` via `dir_fd` (sans jamais modifier les permissions de `/dev/shm`) et écrit via la boucle complète `write_all(fd, data)` (`memoryview`) pour éliminer toute écriture partielle silencieuse.
2. **Hygiène mémoire/environnement** : `load_spec()` retire immédiatement `FIBCOLAB_SPEC_B64` de `os.environ` et efface `spec["data_b64"]` après décodage ; côté Go, `kp.Seed` est mis à zéro (`clear(kp.Seed)`) dès l'injection terminée.
3. **Destruction cryptographique (`shred_file`) et purge `D-08`** : ouvre chaque fichier avec `O_WRONLY | O_NOFOLLOW`, vérifie `stat.S_ISREG(os.fstat(fd).st_mode)`, écrase par blocs de `64 KiB` de zéros + `fsync` + `unlink`, inspecte les résidus via `os.path.lexists` (capturant les symlinks cassés) et propage toute erreur (`rc != 0`).
4. **Supervision des sous-processus et bornes** : `start_new_session=True`, handlers `SIGTERM`/`SIGHUP`/`SIGINT` et `timeout_sec` tuant tout le groupe (`os.killpg`) pour prévenir tout processus orphelin ; `try/except` global dans `main()` garantissant l'émission d'un sentinel JSON structuré ; trames `upload_stream`/`download_stream` confinées aux racines autorisées et bornées en taille ; nonce optionnel dans les marqueurs `BEGIN`/`END`.

---

## 5. Verrouillage `leases.json` et intégrité cryptographique locale

- **Concurrence inter-processus sur `leases.json`** ([`internal/colabcli/leases.go`](../internal/colabcli/leases.go)) : chaque lecture-modification-écriture atomique (`0600` + `fsync` + `Rename`) est protégée par un verrou OS (`flock` sur Unix, lockfile `O_CREATE|O_EXCL` avec backoff et récupération de verrou périmé sous Windows). Les clés SSH (`Provider`, `SessionName`) et Colab (`Endpoint` / `SessionName`) sont isolées pour éviter toute collision.
- **Vérification locale avant publication** : la clé publique Ed25519 ne quitte jamais le contrôle local ; tout certificat rapatrié est re-vérifié par le binaire local `fibtitan verify` / `fibcalc -verify` avec `--require-ed25519` et contrôlé sur `cert.N` et `cert.Sequence`. Les fichiers `--cert-out`, `--report-out` et `--pull-fibc` sont d'abord validés dans un répertoire temporaire puis publiés atomiquement.

---

## 6. Responsabilité opérateur — Résiliation manuelle des VMs SSH

> [!CAUTION]
> **`FibColab` n'appelle aucune API cloud de fournisseur tiers** (Lambda, RunPod, Vast, AWS, GCP, Azure, etc.). En fin d'exécution, sur erreur ou sur annulation avec `--provider ssh`, `FibColab` détruit `/dev/shm/<run_id>`, purge `<remote-work-dir>/<run_id>` (`D-08`) et émet `teardown_notice` (`DefaultSSHTeardownNotice`), mais **la VM louée reste facturée à l'heure tant que l'opérateur ne l'a pas arrêtée ou résiliée manuellement dans la console du fournisseur**.

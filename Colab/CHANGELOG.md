# Journal des modifications — `FibColab` (`Colab/`)

Toutes les modifications notables de `FibColab` (`module github.com/agbruneau/Fib/Colab`) sont documentées dans ce fichier.

Le format s'appuie sur [Keep a Changelog 1.1.0](https://keepachangelog.com/fr/1.1.0/) et le projet adhère au [Gestionnaire sémantique de version 2.0.0](https://semver.org/lang/fr/) avec étiquettes monorepo scopées `Colab/vX.Y.Z`.

---

## [1.0.0] - 2026-12-31

Première version de production de `FibColab` (`go 1.26.1`, `0` dépendance tierce Go, `0` `go.sum`, `0` `unsafe`, `0` `//nolint`, DAG bijectif `9/10/5`, politique `0 CU / 0 USD` par défaut).

### Ajouté

- **Gel du contrat CLI & JSON `fibcolab-v1`** :
  - `Version = "1.0.0"` par défaut et résolution automatique de `Commit` via `runtime/debug.ReadBuildInfo()` (`vcs.revision` court + `-dirty`).
  - `fibcolab version --json` (`report.VersionReport` incluant `schema_version`, `version`, `commit`, `go_version`, `rate_version`, `ok`) et `fibcolab help <subcommand>` / `<subcommand> --help`.
  - Champ `schema_version: "fibcolab-v1"` sur tous les rapports JSON (`ErrorReport`, `AuthCheckReport`, `PlanReport`, `ProbeReport`, `RunReport`, `SessionReport`, `VersionReport`) et `report_schema_version: "fibcolab-v1"` sur `CampaignReport` (tout en préservant `schema_version: "fibtitan-campaign-v1"`).
  - Liste blanche stricte `(subcommand, provider) -> allowed flags` (`internal/cli/flags.go`) avec messages de guidage ciblés (`ExitUsage = 2`) et prise en charge du séparateur POSIX `--`.
  - Drapeau `--resume-run-id <fibcolab-id>` (format strict `^fibcolab-[a-z0-9-]+$`) en complément de `--resume` nu (auto-découverte compatible `FibCockpit`).
- **Verrouillage inter-processus et traçabilité `leases.json`** :
  - Verrouillage fichier OS sur `LeaseStore` (`syscall.Flock` sous Unix, lockfile `O_CREATE|O_EXCL` avec backoff et récupération de verrou périmé sous Windows).
  - Persistance de `RunID`, `RemoteTmpDir` et `RemoteShmDir` dans `LeaseRecord` et isolation par clé `(Provider, SessionName)` en SSH (`FindSSHMatches`).
- **Sonde distante, agent Python et campagne** :
  - Détection `io_backend_mode` (`io_uring_direct`, `pread_pool_direct`, `buffered_fadvise`) dans `remote_agent.py` via `O_DIRECT` + `/proc/sys/kernel/io_uring_disabled` et propagation dans `ProbeReport` / `RunReport`.
  - Support `AgentSpec.Nonce` (sentinelles dédiées `BEGIN:<nonce>` / `END:<nonce>`) et `AgentSpec.TimeoutSec` dérivé de `ctx.Deadline()`.
  - Projection `ProjectedTBWGiB` et vérification `--max-tbw-gib` dès `fibcolab campaign --dry-run`, collecte bornée (`10s`) des rapports/certificats partiels sur échec d'étape, et décodage de `ToomChain`/`BinE2EVerified`.
- **Fuzzing natif `testing.F` (`7` cibles `0-dep`)** :
  - `FuzzBudgetFailClosedInvariants` (`internal/budget`)
  - `FuzzParseNativeTitanCertificate` (`internal/report`)
  - `FuzzPlanAndProbeJSON` (`internal/remoteprobe`)
  - `FuzzParseCLIsAndAgent` et `FuzzValidateRemoteWorkDirAndSSHHost` (`internal/colabcli`)
  - `FuzzParseArgs` et `FuzzParseIndexAndByteSize` (`internal/cli`)
- **Documentation, licence et outillage release** :
  - Fichier [`LICENSE`](LICENSE) Apache-2.0 dédié au module `Colab/`.
  - Corpus documentaire complet sous [`docs/`](docs/ARCH.md) : [`ARCH.md`](docs/ARCH.md), [`CONTRACTS.md`](docs/CONTRACTS.md), [`OPERATIONS.md`](docs/OPERATIONS.md), [`SECURITY.md`](docs/SECURITY.md), [`TESTING.md`](docs/TESTING.md) et refonte de [`README.md`](README.md).
  - Cibles `Makefile` `build-linux-arm64`, `build-all`, `coverage-check`, `fuzz-smoke`, `format`, `stats` et versionnage scopé `Colab/v*`.
  - Parité des portes qualité `scripts/check.ps1` et `scripts/check.sh` (`Initialize-GoToolchain`, `py_compile`, `-CoverageOnly`/`--coverage-only`, `--print-go`, profil de couverture en dossier temporaire, plancher `internal/report >= 95.0%`, smoke binaire enrichi et 4 témoins négatifs `exit 2`).

### Modifié et durci

- **Cycle de vie `SessionLease.Release()`** : sous-contextes isolés (`purge <= 8s`, `ExportLog <= 5s`, budget garanti `>= 15s` exclusivement pour `stopOnRelease`, total `<= 30s < ColabGracePeriod 35s`), suppression du fichier `--config` éphémère après arrêt confirmé, et protection de `reconcileFailedAssign` contre les baux d'autres processus.
- **Gouvernance FinOps (`budget`)** :
  - Inclusion de `max(timeout, ttl)` dans les contrôles CU et USD lorsque `--keep-session` est actif ; rejet *fail-closed* de `session --provider ssh` et de `--burn-rate` avec `--gpu best`/`--fallback-tier`.
  - Comparaison rationnelle exacte (`big.Rat`), plancher `MinRateFloor = 0.001`, borne `MaxProvisionOverhead = 15m` sans débordement `int64`, et filtrage pré-vol complet des tiers de repli (`FallbackTiers`).
- **Transport OpenSSH (`SSHClient`)** : options durcies ajoutées (`ForwardAgent=no`, `ForwardX11=no`, `ControlMaster=no`, `ControlPath=none`, `GlobalKnownHostsFile=none`), formatage IPv6 via `net.JoinHostPort`, rejet des caractères `%`/`"`/`'`, amorce bornée par longueur exacte, et échec de `StopSession` (sans supprimer le bail) si `resp.RC != 0 || resp.Residual != 0`.
- **Agent distant `remote_agent.py`** : `op_write_secret` durci (`O_RDONLY | O_DIRECTORY | O_NOFOLLOW` + `st_uid` + création `0600` via `dir_fd` + boucle `write_all`), suppression immédiate de `FIBCOLAB_SPEC_B64` et `spec["data_b64"]`, `shred_file` par blocs `64 KiB` (`O_WRONLY | O_NOFOLLOW` + `fsync` + contrôle `lexists`), `start_new_session=True` + `os.killpg` sur signal/timeout, lecture `/proc/mounts` noyau et confinement strict de `upload_stream`/`download_stream`.
- **Vérification cryptographique locale et staging atomique** : vérification obligatoire de `cert.N == expectedN`, `effectiveSeq(cert) == expectedSeq` et `Ed25519Verified == true` dans `run`, `cross-verify` et `campaign` (`ExitVerifyFail = 3`), zéroisation immédiate `clear(kp.Seed)`, staging temporaire avant publication atomique `0600` (`--out-dir`, `--pull-fibc`, `--cert-out`, `--report-out` avec `fsync` du répertoire parent POSIX) et `MaxCertBytes = 64 KiB`.
- **Cross-build et cache distant (`bundle` / `remoteprobe`)** : cross-builds `linux/{amd64,arm64}` strippés (`-ldflags="-s -w"`), validation fraîcheur/architecture de `ReusePrebuilt`, parallélisation `BuildLocalHostArtifacts`, cache distant indexé par SHA-256 binaire propre et `EnginesSHA256`, alignement `PlanOffline` sur `GPU/` (`R0 <= 92` pour `lucas`/`pair`, réserve `6 GiB` OS), `readelf` obligatoire et refus *fail-closed* de CUDA sur `aarch64` (`ErrCUDAAarch64Unsupported`).
- **Notebook compagnon `notebooks/fibcolab_ondemand.ipynb`** : support `SEQUENCE` (`fib`/`lucas`/`pair`) et `TitanCert v1.2`, dérivation Ed25519 RFC 8032 en Python pur + vérification obligatoire `-require-ed25519`, destruction garantie de la graine dans `finally:`, cache découplé `cache/bin/<sha>/` + `cache/engines/<sha>/` (avec replis rétrocompatibles), contrôle `readelf`, `REPO_REF=Colab/v1.0.0`.
- **Scripts de fumée opt-in** : `remote_smoke_optin.sh` et `ssh_smoke_optin.sh` (`100755`) compilent avec `-ldflags`, valident le JSON structuré en Python 3 (`ok`, `REMOTE_DUAL_ENGINE_AGREEMENT`, `remote_purged`, `session_stopped`), et exécutent un pré-contrôle `0 USD` `--dry-run` côté SSH.

### Corrigé

- Frontière exacte de segment dans `IsUnsafeSpillFS` après `path.Clean` (`/mnt/gpu-nvme/...` et `/content/driver` autorisés ; `/mnt/g` et `/content/drive` rejetés).
- Élimination des faux positifs `"not found"` / nombres isolés dans `ClassifyCLIError`, gestion des virgules dans `ParseUsageOutput` (`1,234.56`), validation de version minimale `google-colab-cli >= 0.8.1` (`ErrColabVersionUnsupported`) et propagation `WSL_UTF8=1` + `WSLENV` (`/w` corrigé).
- Neutralisation déterministe des séquences ANSI CSI et octets de contrôle dans `format.go`, affichage explicite `unmeasured`/`unrated` dans `plan`, et retour `ExitRuntimeIO (4)` si l'écriture sur `stdout` échoue.
- Préservation de `ExitTimeout (5)` / `ERR_CANCELED` via `%w` et sentinelles `exitnorm.go` complètes (`ErrInvalidNTTLen`, `ErrInvalidProvisionOverhead`, `ErrExceedsColabLimit`, `ErrCUDAAarch64Unsupported`, `ErrColabVersionUnsupported`).
- Rejet des valeurs flottantes non finies (`NaN`/`Inf`) dans `MarshalCanonicalJSON` et ajout des entrées manquantes dans `.gitignore` (`*.report.json`, `leases.json`, `campaign_profile_*/`).

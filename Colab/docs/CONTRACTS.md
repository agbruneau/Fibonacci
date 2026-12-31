# Contrats CLI, codes de sortie et schémas JSON — `FibColab` (`Colab/` — v1.0.0)

> **Contrat gelé `v1.0.0`** : schéma JSON **`fibcolab-v1`**, codes de sortie **`ARC-07`**, taxonomie de **`13` `error_code`**, compatibilité garantie avec `FibCockpit` ([`Cockpit/internal/adapters/colab.go`](../../Cockpit/internal/adapters/colab.go)).
> **Références liées** : [`README.md`](../README.md) · [`ARCH.md`](ARCH.md) · [`OPERATIONS.md`](OPERATIONS.md) · [`SECURITY.md`](SECURITY.md) · [`TESTING.md`](TESTING.md) · [`CHANGELOG.md`](../CHANGELOG.md).

---

## 1. Versionnage sémantique et identité de build

- **Version par défaut** : `Version = "1.0.0"` dans [`internal/cli/run.go`](../internal/cli/run.go).
- **Injection `-ldflags`** : `Makefile`, `scripts/check.ps1`, `scripts/check.sh` et les scripts opt-in résolvent les tags Git scopés `Colab/v*` (en retirant le préfixe `Colab/v` ou `Colab/`, avec repli `1.0.0`) et injectent `internal/cli.Version` et `internal/cli.Commit`.
- **Résolution automatique du commit** : lorsque `Commit == "unknown"`, `fibcolab` inspecte `runtime/debug.ReadBuildInfo()` (`vcs.revision` tronqué à 7 caractères + suffixe `-dirty` si `vcs.modified == "true"`).

---

## 2. Sous-commandes CLI et règles syntaxiques

`fibcolab` utilise un parseur manuel sans `flag` ([`internal/cli/parse.go`](../internal/cli/parse.go), [`internal/cli/flags.go`](../internal/cli/flags.go)) qui accepte les formes `--flag value`, `--flag=value`, le séparateur POSIX `--` (fin des options), et rejette tout drapeau inconnu ou non autorisé pour la combinaison `(subcommand, provider)` en `ExitUsage (2)` avec un indice de correction ciblé.

| Sous-commande | Coût par défaut | Synopsis canonique |
|---|---:|---|
| `auth-check` | `0 CU` | `fibcolab auth-check [--auth adc\|oauth2] [--lease-file <path>] [--json] [-q] [--progress-stderr]` |
| `plan` | `0 CU / 0 USD` | `fibcolab plan <N> [--provider colab\|ssh] [--sequence fib\|lucas\|pair] [--gpu-profile <prof>] [--mode gpu\|cpu\|cross-verify] [--allow-unmeasured] [--high-mem] [--burn-rate <f>] [--hourly-rate-usd <f>] [--timeout <dur>] [--remote-fibc-verify] [--json]` |
| `probe` | Opt-in | `fibcolab probe [--provider colab\|ssh] [--gpu <tier>] [gardes budgétaires] [--timeout <dur>] [--ttl <dur>] [-s <nom>] [--keep-session] [--fallback-tier] [--fallback-cpu] [--high-mem] [--allow-unmeasured] [--burn-rate <f>] [--export-notebook <path>] [--lease-file <path>] [--json]` |
| `run` | Opt-in | `fibcolab run <N> [--provider colab\|ssh] [--sequence fib\|lucas\|pair] [--mode gpu\|cpu] [--gpu <tier>] [gardes budgétaires] [options calcul/sorties]` |
| `cross-verify` | Opt-in | `fibcolab cross-verify <N> [--provider colab\|ssh] [--sequence fib\|lucas\|pair] [--gpu <tier>] [gardes budgétaires] [--remote-fibc-verify] [options calcul/sorties]` |
| `campaign` | `0 USD` en `--dry-run`, sinon opt-in | `fibcolab campaign --provider ssh [--sequence fib\|lucas\|pair] [--profile A\|B] [--steps <N1,N2,...>] [--dry-run] [gardes SSH] [--timeout <dur>] [--campaign-timeout <dur>] [--ttl <dur>] [--max-tbw-gib <u64>] [--min-nvme-gbs <f>] [--merkle-chunk <sz>] [--leaf-limbs <u64>] [--checkpoint-policy <p>] [--fallback-cpu] [--out-dir <dir>] [--report-out <path>] [-s <nom>] [--keep-session] [--lease-file <path>] [--json]` |
| `session` | Opt-in (`up`), `0 CU` (`status\|url\|stop`) | `fibcolab session <up\|status\|url\|stop> [-s <nom>] [--auth adc\|oauth2] [--lease-file <path>] [gardes Colab + --ttl sur up] [--json]` |
| `stop` | `0 CU / 0 USD` | `fibcolab stop [--provider colab\|ssh] <-s <nom\|endpoint> \| --orphans \| --all> [--auth adc\|oauth2] [options SSH si ssh] [--lease-file <path>] [--json]` |
| `version` | `0 CU` | `fibcolab version \| -v \| --version [--json] \| version -h \| --help` |
| `help` | `0 CU` | `fibcolab help [subcommand] \| <subcommand> -h \| --help` |

### Règles de liste blanche `(subcommand, provider)` bloquantes (`ExitUsage = 2`)

- **Séparation stricte Colab vs SSH** : les drapeaux `--auth`, `--yes-spend-cu`, `--max-cu`, `--burn-rate`, `--high-mem`, `--fallback-tier` et `--export-notebook` sont refusés avec `--provider ssh` ; les drapeaux `--ssh-*`, `--remote-work-dir`, `--yes-spend-usd`, `--hourly-rate-usd`, `--max-usd` et `--campaign-timeout` sont refusés avec `--provider colab`.
- **Rejets ciblés** :
  - `--tpu` : toujours rejeté (`NoColabTPU`).
  - `session --provider ssh` : rejeté (la gestion de session réutilisable Colab n'existe pas en SSH).
  - `--dry-run` hors `campaign` : rejeté (utiliser `fibcolab plan`).
  - `--gpu` sur `plan` (utiliser `--gpu-profile`) et `--gpu-profile` hors `plan` (utiliser `--gpu`).
  - `--mode` sur `cross-verify` (exécute toujours CPU + GPU) ; `--remote-fibc-verify` sur `run` (`cross-verify` et `plan` uniquement).
  - `--report-out` sur `probe` (utiliser `--json` et rediriger `stdout`).
  - `--burn-rate` combiné avec `--gpu best`/`auto` ou `--fallback-tier` : rejeté pour éviter une sous-estimation silencieuse sur d'autres tiers.
  - `--checkpoint`, `--checkpoint-policy`, `--resume`, `--resume-run-id` en `--mode cpu` : rejetés.
  - `--resume` et `--resume-run-id` sur `campaign` : rejetés (utiliser `--checkpoint-policy`).
  - `--cpu-algo` limité à `fast`, `matrix`, `all` (`fft`, `gmp` et `--with-gmp` rejetés).
- **Validation pré-vol des chemins (`0 CU / 0 USD`)** : `--cert-out`, `--report-out`, `--pull-fibc`, `--export-notebook`, `--lease-file` et `--out-dir` rejettent toute chaîne vide, blanche, préfixée par `-` ou contenant un octet de contrôle ; une cible fichier ne peut pas pointer sur un dossier existant et `--out-dir` ne peut pas pointer sur un fichier régulier.
- **Validation des indices et tailles** : `<N>` accepte les suffixes décimaux `k`/`m`/`b`/`g`/`t` (jusqu'à `2_500_000_000_000_000_000` ; `N < 2T` sur `--provider colab`) ; `--merkle-chunk` accepte `0` ou `1M..64M` (défaut `16M`) ; `--max-pull-bytes` défaut `64M` ; `--steps` normalise les espaces (`"1M, 2M"` -> `"1M,2M"`).
- **Validation `--resume-run-id`** : format strict `^fibcolab-[a-z0-9-]+$`. Le drapeau booléen nu `--resume` reste accepté pour la compatibilité `FibCockpit` et auto-découvre sur la VM distante le dernier `<work_dir>/fibcolab-*/ckpt` compatible avec `target_n`.

---

## 3. Variables d'environnement

| Variable | Consommateur | Effet et contrat |
|---|---|---|
| `FIBCOLAB_COLAB_BIN` | [`internal/colabcli/wsl_client.go`](../internal/colabcli/wsl_client.go) | Chemin explicite vers `google-colab-cli` (`colab`), sans shell. |
| `FIBCOLAB_SSH_BIN` | [`internal/colabcli/ssh_client.go`](../internal/colabcli/ssh_client.go) | Chemin explicite vers le binaire OpenSSH (`ssh`), sans shell. |
| `FIBCOLAB_REPO_ROOT` | [`internal/bundle/bundle.go`](../internal/bundle/bundle.go) | Chemin racine du monorepo `Fibonacci/` pour localiser `CPU/` et `GPU/` hors répertoire de travail. |
| `COLAB_CLI_ASSIGN_RETRIES` | [`internal/colabcli/wsl_client.go`](../internal/colabcli/wsl_client.go) | Nombre de tentatives d'allocation propagé à `google-colab-cli` (et via `WSLENV` sous Windows). |
| `COLAB_CLI_RETRY_BACKOFF` | [`internal/colabcli/wsl_client.go`](../internal/colabcli/wsl_client.go) | Délai de backoff propagé à `google-colab-cli` (et via `WSLENV`). |
| `COLAB_CLI_REQUEST_TIMEOUT` | [`internal/colabcli/wsl_client.go`](../internal/colabcli/wsl_client.go) | Timeout HTTP proxy propagé à `google-colab-cli` (et via `WSLENV`). |
| `WSL_UTF8` / `WSLENV` | [`internal/colabcli/wsl_client.go`](../internal/colabcli/wsl_client.go) | Positionné automatiquement (`WSL_UTF8=1`) par `WSLClient` sous Windows 11 pour garantir l'encodage UTF-8 et la transmission des variables `COLAB_CLI_*`. |
| `GOTOOLCHAIN` | [`internal/bundle/bundle.go`](../internal/bundle/bundle.go), `scripts/check.*` | Forcé à `local` dans les invocations Go internes et les portes qualité. |
| `FIBCOLAB_ALLOW_NO_RACE` | [`scripts/check.ps1`](../scripts/check.ps1) | Opt-out explicite (`1`) hors porte permettant d'exécuter `check.ps1` sans compilateur C (`-race`). |
| `FIBCOLAB_LIVE_CU` | [`scripts/remote_smoke_optin.sh`](../scripts/remote_smoke_optin.sh) | Verrou opt-in (`1`) exigé pour lancer la fumée Google Colab (`<= 0.35 CU`, `exit 2` sinon). |
| `FIBCOLAB_LIVE_SSH` | [`scripts/ssh_smoke_optin.sh`](../scripts/ssh_smoke_optin.sh) | Verrou opt-in (`1`) exigé pour lancer la fumée SSH (`<= 0.50 USD`, `exit 2` sinon), accompagné de `FIBCOLAB_SSH_HOST`, `FIBCOLAB_SSH_USER`, `FIBCOLAB_SSH_KEY`, `FIBCOLAB_HOURLY_RATE_USD` et `FIBCOLAB_SSH_TIMEOUT` (défaut `5m`). |

---

## 4. Codes de sortie `ARC-07` et taxonomie `error_code`

### 4.1 Codes de sortie `ARC-07` ([`internal/orchestrator/exitnorm.go`](../internal/orchestrator/exitnorm.go))

| Code | Constante Go | Signification contractuelle |
|---:|---|---|
| **`0`** | `ExitOK` | Succès complet incluant vérification locale et libération/purge distante. |
| **`2`** | `ExitUsage` | Erreur de syntaxe CLI, flag interdit, consentement manquant (`--yes-spend-*`), dépassement budget (`--max-cu`/`--max-usd`), plafond `--timeout`/`--ttl`/`--max-pull-bytes` ou configuration SSH/mode invalide. |
| **`3`** | `ExitVerifyFail` | Échec cryptographique (`Ed25519`, `cert.N`/`cert.Sequence`, `CompareCerts`, mismatch `fibc_sha256`/`lucc_sha256`/Pell ou échec self-test CUDA `F(1M)`). |
| **`4`** | `ExitRuntimeIO` | Échec d'authentification ADC, quota/rate-limit, RAM/disque/FS insuffisant, toolchain manquante (`g++`/`readelf`/`aarch64` CUDA), transport Colab/SSH, ou erreur d'écriture sur `stdout`. |
| **`5`** | `ExitTimeout` | Expiration de `--timeout` / `--campaign-timeout` ou annulation par signal OS (`SIGINT`/`SIGTERM`/`context.Canceled`). |

Normalisation des codes distants :
- **`fibcalc` (`CPU/`)** : `0 -> 0`, `2 | 130 -> 5` (`ExitTimeout`), `3 -> 3` (`ExitVerifyFail`), autre `-> 4` (`ExitRuntimeIO`).
- **`fibtitan` (`GPU/`)** : `0 -> 0`, `3 -> 3` (`ExitVerifyFail`), `5 -> 5` (`ExitTimeout`), autre (y compris `2` distant) `-> 4` (`ExitRuntimeIO`).
- **`google-colab-cli`** : `0 -> 0`, autre `-> 4` (`ExitRuntimeIO`).

### 4.2 Taxonomie des `13` `error_code` canoniques

Alignée mécaniquement par la Règle 7c de [`scripts/verify_docs.go`](../../scripts/verify_docs.go) (`8` `CPU/` $\subset$ `13` `GPU/`/`Colab/` $\subset$ `16` `Cockpit/`) :

| `error_code` | Code `ARC-07` typique | Sentinelles / causes principales |
|---|---:|---|
| `OK` | `0` | Exécution nominale sans erreur. |
| `ERR_USAGE` | `2` | Syntaxe, liste blanche flags, consentement, bornes FinOps/timeouts, configuration SSH invalide. |
| `ERR_VERIFY_FAILED` | `3` | Mismatch `CompareCerts`, signature Ed25519 invalide, `(N, Sequence)` non conforme, échec `fibtitan verify`. |
| `ERR_BINARY_MISSING` | `4` | `colabcli.ErrColabNotFound`, `colabcli.ErrColabVersionUnsupported` (`< 0.8.1`), binaire local introuvable. |
| `ERR_PREFLIGHT_RAM` | `4` | `remoteprobe.ErrInsufficientRAM` (après réserve `6 GiB` OS), `remoteprobe.ErrMissingDevShm`. |
| `ERR_PREFLIGHT_DISK` | `4` | `remoteprobe.ErrInsufficientDisk` (réserve `35 GiB`), `remoteprobe.ErrUnsafeSpillFS`, `remoteprobe.ErrExceedsColabLimit` (`>= 2T` sur Colab). |
| `ERR_AUTH_COLAB` | `4` | `colabcli.ErrAuthRequired` (ADC absent, expiré ou scopes manquants). |
| `ERR_QUOTA_COLAB` | `4` | `colabcli.ErrQuotaUnavailable`, `colabcli.ErrRateLimited` (HTTP `429`/`503`/capacité épuisée). |
| `ERR_UNMEASURED_RANGE` | `2` / `4` | `budget.ErrUnmeasuredBurnRate` (tier sans barème mesuré), `remoteprobe.ErrUnmeasuredRange` (`CPU > 100B`). |
| `ERR_TOOLCHAIN_MISSING` | `4` | `remoteprobe.ErrMissingToolchain` (`g++`/`make`/`readelf`/`avx2`/`bmi2`), `remoteprobe.ErrCUDAAarch64Unsupported`. |
| `ERR_RUNTIME_IO` | `4` | Transport SSH/Colab, erreur `remote_agent.py`, I/O locale ou échec d'écriture `stdout`. |
| `ERR_TIMEOUT` | `5` | `context.DeadlineExceeded` (`--timeout` ou `--campaign-timeout`). |
| `ERR_CANCELED` | `5` | `context.Canceled` (`SIGINT`, `SIGTERM`, `CTRL_BREAK_EVENT`). |

---

## 5. Schémas JSON `fibcolab-v1` et garantie de stabilité

Tous les rapports JSON ([`internal/report/report.go`](../internal/report/report.go)) respectent cinq invariants stricts :

1. **Identifiant de schéma** : `schema_version: "fibcolab-v1"` sur `VersionReport`, `ErrorReport`, `AuthCheckReport`, `PlanReport`, `ProbeReport`, `RunReport` et `SessionReport`. Sur `CampaignReport`, `schema_version` conserve la version amont `fibtitan-campaign-v1` tandis que `report_schema_version` porte `"fibcolab-v1"`.
2. **Sérialisation `uint64 -> string`** : tous les compteurs et indices `uint64` (`n`, `bitlen`, `limbs`, `lucas_bitlen`, `lucas_limbs`, `result_bytes`, `leaf_limbs`, `leaf_ntt_len`, `peak_ram_bytes`, `peak_disk_bytes`, `elapsed_ms`, `merkle_chunk_bytes`, `ttl_sec`, etc.) utilisent `json:",string"` afin d'éviter toute perte de précision IEEE-754 (`> 2^53 - 1`) côté JavaScript/TypeScript (`BigInt` dans `FibCockpit`).
3. **Rejet des flottants non finis** : `MarshalCanonicalJSON` échoue en `ErrNonFiniteFloat` sur tout `NaN` ou `±Inf` et termine chaque payload JSON indenté par un unique `\n` (LF).
4. **Additivité stricte en `1.x`** : les champs existants et leurs types JSON ne changent pas en version mineure ; les nouveaux champs sont optionnels (`omitempty`).
5. **Sorties texte durcies** : `format.go` supprime de façon déterministe toute séquence ANSI CSI et tout octet de contrôle (`< 0x20` ou `0x7f`) des sorties mono-lignes.

### Inventaire des types de rapports `fibcolab-v1`

| Commande (`--json`) | Struct Go | Champs structurants principaux |
|---|---|---|
| `version --json` | `VersionReport` | `schema_version`, `version`, `commit`, `go_version`, `rate_version`, `ok` |
| *(Erreur avant rapport)* | `ErrorReport` | `schema_version`, `ok: false`, `error_code`, `exit_code`, `error` |
| `auth-check --json` | `AuthCheckReport` | `schema_version`, `colab_bin`, `colab_version`, `auth_mode`, `email`, `scopes`, `missing_scopes`, `usage_balance_cu`, `sessions`, `orphan_sessions`, `ok`, `error_code`, `remediation_hint` |
| `plan --json` | `PlanReport` | `schema_version`, `n`, `sequence`, `bitlen`, `limbs`, `lucas_bitlen`, `lucas_limbs`, `result_bytes`, `regime`, `strategy`, `peak_ram_bytes`, `peak_disk_bytes`, `rate_version`, `burn_rate_cu_hour`, `burn_rate_measured`, `estimated_max_cu`, `hourly_rate_usd`, `estimated_max_usd`, `feasible`, `warnings` |
| `probe --json` | `ProbeReport` | `schema_version`, `session`, `endpoint`, `provider`, `gpu_tier`, `remote_arch`, `gpu_name`, `gpu_compute_cap`, `ram_avail_bytes`, `tmp_fs_type`, `spill_fs`, `work_fs_type`, `dev_shm_bytes`, `io_backend_mode`, `toolchain_ready`, `rate_version`, `session_stopped`, `teardown_notice`, `ok` |
| `run` / `cross-verify --json` | `RunReport` | `schema_version`, `command`, `mode`, `sequence`, `n`, `proof_status`, `sci`, `fibc_sha256`, `lucc_sha256`, `lucas_identity_ok`, `merkle_root_sha256`, `ed25519_verified`, `local_verify_status`, `gpu`, `cpu`, `comparison`, `rate_version`, `estimated_max_cu`, `estimated_max_usd`, `io_backend_mode`, `remote_arch`, `remote_purged`, `session_stopped`, `teardown_notice`, `ok` |
| `campaign --json` | `CampaignReport` | `report_schema_version` (`"fibcolab-v1"`), `schema_version` (`"fibtitan-campaign-v1"`), `sequence`, `provider`, `profile`, `dry_run`, `projected_tbw_gib`, `measured_tbw_gib`, `overall_status`, `steps[]` (`CampaignStepSummary` incl. `toom_chain`, `bin_e2e_verified`, `ed25519_verified`), `cert_paths`, `remote_purged`, `session_stopped`, `teardown_notice`, `ok` |
| `session` / `stop --json` | `SessionReport` | `schema_version`, `action`, `provider`, `session`, `endpoint`, `gpu_tier`, `url`, `rate_version`, `burn_rate_cu_hour`, `estimated_max_cu`, `ttl_sec`, `expires_at`, `sessions`, `stopped_sessions`, `failed_sessions`, `ok` |

---

## 6. Rangs de preuve cryptographique (`SEC-COL-06`) et `TitanCert`

| Rang | `proof_status` | Condition exacte |
|---:|---|---|
| **3** | `LOCAL_FIBC_VERIFIED_END_TO_END` | Artefact `.fibc`/`.lucc` rapatrié via `--pull-fibc` (sous `--max-pull-bytes`) et vérifié localement de bout en bout avec défis frais. |
| **2** | `REMOTE_DUAL_ENGINE_AGREEMENT` | `cross-verify` : accord cryptographique complet `CPU` (`fibcalc`) × `GPU` (`fibtitan`) + vérification locale Ed25519 et `(cert.N, cert.Sequence)`. |
| **1** | `REMOTE_CERT_CONSISTENT` | `run` mono-moteur : `TitanCert v1.1/v1.2` signé en `/dev/shm`, vérifié localement (algébrique + Ed25519 + `(N, Sequence)`), sans preuve `.fibc` locale. |
| **0** | `NONE` | Aucune preuve cryptographique produite (ex. échec avant vérification). |

`NativeTitanCertificate` ([`internal/report/report.go`](../internal/report/report.go)) conserve les **`37` tags JSON** verrouillés à 4 voies par la Règle 7b de [`scripts/verify_docs.go`](../../scripts/verify_docs.go) et impose `MaxCertBytes = 64 KiB` au décodage (`ParseNativeTitanCertificate`).

---

## 7. Flux de progression `stderr` et compatibilité `FibCockpit`

- **Progression `stderr`** : en l'absence de `-q`/`--quiet` (ou avec `--progress-stderr`), `fibcolab` émet des lignes structurées `[worker] phase=<nom> ...` sur `stderr` et propage `-progress-stderr` à `fibcalc` distant. `stdout` reste exclusivement réservé au rapport final (JSON ou texte).
- **Contrat `FibCockpit`** : `Cockpit/internal/adapters/colab.go` consomme les DTOs `fibcolab-v1` (tolérants aux champs additifs), envoie `--resume` nu, `--checkpoint-policy`, `--checkpoint`, `--lease-file` et `plan <N> --gpu-profile <prof> --mode <mode> --json`, et applique une grâce d'extinction `ColabGracePeriod = 35s` couverte par le budget `SessionLease.Release() <= 30s`.

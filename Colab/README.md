# `FibColab v1.0.0` (`Colab/`) — Orchestrateur Google Colab & VMs GPU SSH à la demande

> **Monorepo [`agbruneau/Fibonacci`](../README.md)** · [`CPU/` (`FibCalc v6.0.0`)](../CPU/README.md) · [`GPU/` (`FibTitan`)](../GPU/README.md) · **`Colab/` (`FibColab v1.0.0`, ici)** · [`Cockpit/` (`FibCockpit v1.3`)](../Cockpit/README.md)

`FibColab v1.0.0` (`module github.com/agbruneau/Fib/Colab`, Go `1.26.1`, **`0` dépendance tierce Go**, **`0` `go.sum`**, **`0` `unsafe`**, **`0` `//nolint`**, DAG bijectif **`9` paquets / `10` arêtes / `5` feuilles**) pilote en boîte noire les binaires compilés de [`CPU/`](../CPU/README.md) (`fibcalc`) et [`GPU/`](../GPU/README.md) (`fibtitan`, `fibtitan-cuda`, `fibtitan-cpu`) sur une VM Google Colab éphémère (`--provider colab`, défaut) ou sur une VM GPU NVMe distante via OpenSSH durci (`--provider ssh`), sans aucun import Go croisé ni couplage dans `CPU/` ou `GPU/`.

> **Politique `0 CU / 0 USD` par défaut** : toute allocation de VM Colab exige `--yes-spend-cu` (`--max-cu` défaut `10.0` dans `(0, 50.0]`, `--timeout` et `--ttl <= 50m`) ; toute connexion SSH payante (`--provider ssh`) exige `--yes-spend-usd`, `--hourly-rate-usd >= 0.001`, `--max-usd` (défaut `5.00` dans `(0, 100.0]`), `--timeout <= 12h` par calcul/palier et `--campaign-timeout <= 24h`. Purge distante `/dev/shm` + `<work_dir>/<run_id>` garantie (`D-08`) sous budget `SessionLease.Release() <= 30s`. **`100 %` des tests automatisés, fuzzers et portes locales consomment `0 CU / 0 USD`.**

---

## Prérequis (`0 CU / 0 USD`)

1. **Go `>= 1.26.1`** ([`go.mod`](go.mod), détection automatique locale dans `Makefile` et `scripts/check.{ps1,sh}`) + compilateur C (`gcc`/`clang`, `CGO_ENABLED=1`) pour `-race` dans les portes qualité ; outils épinglés dans [`scripts/tools.env`](scripts/tools.env) (`golangci-lint@v2.15.0`, `govulncheck@v1.7.0`).
2. **`google-colab-cli` (`>= 0.8.1`)** dans WSL2/Linux (`~/.local/bin/colab`, résolu sans shell via `FIBCOLAB_COLAB_BIN` ou `wsl.exe -e`, rejet *fail-closed* si `< 0.8.1`) avec authentification ADC `4` scopes pour `--provider colab` :
   ```bash
   gcloud auth application-default login \
     --scopes=openid,https://www.googleapis.com/auth/cloud-platform,https://www.googleapis.com/auth/userinfo.email,https://www.googleapis.com/auth/colaboratory
   ```
3. **Client OpenSSH (`ssh`)** (optionnel, requis uniquement pour `--provider ssh`, résolu sans shell ou via `FIBCOLAB_SSH_BIN`).

---

## Sous-commandes CLI (`fibcolab-v1`)

| Sous-commande | Coût par défaut | Rôle principal |
|---|---:|---|
| `fibcolab auth-check [--auth adc\|oauth2] [--lease-file <p>] [--json]` | `0 CU` | Vérifie `colab version >= 0.8.1`, `whoami` (`4` scopes ADC), solde CU et sessions actives/orphelines. |
| `fibcolab plan <N> [--provider colab\|ssh] [--sequence fib\|lucas\|pair] --gpu-profile <prof> [--mode gpu\|cpu\|cross-verify] [--json]` | `0 CU / 0 USD` | Dimensionnement exact Q128 (`bitlen`, `limbs`, `lucas_bitlen`, `S_FIBC`/`S_LUCC`), régime `R0..R3`, faisabilité RAM/disque (`6 GiB` OS) et pire cas CU/USD. |
| `fibcolab probe [--provider colab\|ssh] [--gpu <tier>] [gardes budget] [--json]` | Opt-in | Sonde matériel/toolchain (`g++`, `make`, `readelf`, `nvcc`, `avx2`/`bmi2`, `io_backend_mode`, `/proc/mounts`) puis libère la session sauf `--keep-session`. |
| `fibcolab run <N> [--provider colab\|ssh] [--sequence fib\|lucas\|pair] [--mode gpu\|cpu] [--gpu <tier>] [gardes budget] [flags]` | Opt-in | Cross-build `linux/{amd64,arm64}` (`-ldflags="-s -w"`), cache SHA-256 distant, signature `TitanCert v1.1/v1.2` Ed25519 en `/dev/shm` (`0600`), vérification locale `(N, Sequence, Ed25519)` et purge `D-08`. |
| `fibcolab cross-verify <N> [--provider colab\|ssh] [--sequence fib\|lucas\|pair] [--gpu <tier>] [--merkle-chunk 16M] [--remote-fibc-verify] [gardes budget] [flags]` | Opt-in | Exécute `fibcalc` (`CPU/`) et `fibtitan` (`GPU/`) sur la même VM, compare les certificats `TitanCert v1.1/v1.2` (`fibcalc -compare-cert`, incl. `lucc_sha256` et Pell) et optionnellement les `.fibc`/`.lucc` en 2 passes séquentielles. |
| `fibcolab campaign --provider ssh [--sequence fib\|lucas\|pair] [--profile A\|B] [--steps ...] [--dry-run] [gardes SSH] [flags]` | `0 USD` en `--dry-run`, sinon opt-in | Orchestre `fibtitan campaign` sur VM GPU NVMe (`x86_64`/`aarch64`, `--timeout <= 12h`/palier, `--campaign-timeout <= 24h`, `--remote-work-dir` défaut `/var/tmp/fibcolab`), projection TBW, rapatriement `campaign_report.json` + `TitanCert` (`<= 4–6 KiB`), vérification Ed25519 et purge `D-08`. |
| `fibcolab session <up\|status\|url\|stop> [-s <nom>] [flags]` | Opt-in (`up`) / `0 CU` | Gère une session Google Colab réutilisable bornée par `--ttl <= 50m` (`--provider colab` uniquement). |
| `fibcolab stop [--provider colab\|ssh] <-s <nom\|endpoint> \| --orphans \| --all> [--json]` | `0 CU / 0 USD` | Libère une session, les orphelins suivis dans `leases.json` (`[?] <endpoint>`) ou toutes les sessions actives. |
| `fibcolab version \| -v \| --version [--json]` | `0 CU` | Affiche version (`1.0.0`), commit VCS, version Go et `rate_version` (`VersionReport` en `--json`). |
| `fibcolab help [subcommand] \| -h \| --help` | `0 CU` | Affiche l'aide globale ou détaillée par sous-commande. |

### Drapeaux clés et matrice stricte

`fibcolab` applique une liste blanche stricte `(subcommand, provider) -> allowed flags` (avec support du séparateur POSIX `--` et rejet guidé en `ExitUsage = 2`) :

- **Budget & sélection Colab** : `--provider colab`, `--auth adc|oauth2`, `--gpu best|auto|none|T4|L4|G4|A100|H100`, `--gpu-profile T4|L4|A100-40|A100-80|H100-80|G4-96|CPU` (`plan`), `--yes-spend-cu`, `--max-cu`, `--burn-rate` (`>= 0.001`, interdit avec `--gpu best`/`--fallback-tier`), `--allow-unmeasured`, `--high-mem`, `--fallback-tier`, `--export-notebook`.
- **Transport & budget SSH** : `--provider ssh`, `--ssh-host`, `--ssh-port`, `--ssh-user`, `--ssh-key`, `--ssh-known-hosts`, `--remote-work-dir`, `--yes-spend-usd`, `--hourly-rate-usd` (`>= 0.001`), `--max-usd`, `--campaign-timeout`.
- **Calcul, reprise, preuves & sorties** : `--sequence fib|lucas|pair`, `--mode gpu|cpu|cross-verify`, `--cpu-algo fast|matrix|all`, `--merkle-chunk 0|1M..64M` (défaut `16M`), `--challenge-primes 16..32`, `-p`/`--precision 1..34`, `--remote-fibc-verify`, `--pull-fibc`, `--max-pull-bytes` (défaut `64M`), `--cert-out`, `--report-out`, `--out-dir`, `--profile A|B`, `--steps`, `--dry-run` (`campaign`), `--max-tbw-gib`, `--min-nvme-gbs`, `--leaf-limbs`, `--checkpoint`, `--checkpoint-policy auto|half|quarter|all|off`, `--resume`, `--resume-run-id fibcolab-<id>`, `--timeout`, `--ttl`, `-s`/`--session`, `--keep-session`, `--orphans`, `--all`, `--fallback-cpu`, `--lease-file`, `--progress-stderr`, `--json`, `-q`/`--quiet`.

Détail exhaustif des drapeaux, variables d'environnement (`FIBCOLAB_*`, `COLAB_CLI_*`), codes `ARC-07` (`0`/`2`/`3`/`4`/`5`), `13` `error_code` et schémas JSON `fibcolab-v1` : **[`docs/CONTRACTS.md`](docs/CONTRACTS.md)**.

---

## Exemples rapides

```bash
# 1. Version, contrôle hors-ligne et authentification (0 CU / 0 USD)
fibcolab version --json
fibcolab auth-check --json
fibcolab plan 10B --gpu-profile L4 --mode cross-verify --sequence pair --json
fibcolab campaign --provider ssh --profile B --steps 1M --dry-run --json

# 2. Certification croisée CPU x GPU sur L4 (0 o .fibc/.lucc disque, TitanCert v1.2 + Merkle 16M + Ed25519)
fibcolab cross-verify 10B --sequence pair --gpu L4 --fallback-tier --merkle-chunk 16M --challenge-primes 32 \
  --yes-spend-cu --max-cu 10.0 --cert-out colab_10b_pair.cert.json --report-out colab_10b_pair.report.json --json

# 3. Libération des sessions orphelines éventuelles (0 CU)
fibcolab stop --orphans

# 4. Campagne Profil B via OpenSSH durci (VM GPU NVMe, opt-in USD/h)
fibcolab campaign --provider ssh --profile B \
  --ssh-host gpu-nvme.example.internal --ssh-user ubuntu --ssh-key ~/.ssh/id_ed25519 \
  --remote-work-dir /var/tmp/fibcolab --hourly-rate-usd 2.50 --max-usd 25.0 --yes-spend-usd \
  --timeout 6h --campaign-timeout 24h --out-dir ./campaign_profile_b --json
```

---

## Barèmes CU/h, sélection `--gpu best`, SSH durci & résiliation fournisseur

- **Barèmes mesurés (`RateVersion = "2026-12-23"`)** : `L4 = 3.09` CU/h (`RateL4CUHour`), `A100 = 13.10` CU/h (`RateA100CUHour`). Tout autre tier concret (`T4`, `G4`, `H100`, `none`) échoue en mode *fail-closed* sans `--burn-rate` explicite (`>= 0.001`) ni `--allow-unmeasured`.
- **Marge de démarrage VM (`DefaultProvisionOverhead = 45s`)** : ajoutée à `max(timeout, ttl)` (avec `--keep-session`) ou `--timeout` dans le contrôle rationnel exact (`big.Rat`) `EstimatedMaxCU = rate * (effectiveDuration + 45s).Hours()`.
- **Meilleur GPU sur demande (`--gpu best` / `--gpu auto`) & repli décroissant (`descendingFallbackOrder`)** : `["H100", "G4", "A100", "L4", "T4", "none"]` (filtré pré-vol par faisabilité RAM/disque et `--max-cu`, sans jamais envoyer `--high-mem` à `H100`/`G4`/`L4`, avec propagation `WSL_UTF8=1` + `WSLENV` et réconciliation des orphelins `[?]`).
- **Transport OpenSSH durci (`--provider ssh`, `0` shell)** : `-F none`, `-T`, `BatchMode=yes`, `StrictHostKeyChecking=yes`, `IdentitiesOnly=yes`, `ForwardAgent=no`, `ForwardX11=no`, `ClearAllForwardings=yes`, `PermitLocalCommand=no`, `ControlMaster=no`, `ControlPath=none`, `GlobalKnownHostsFile=none`, `--`, amorce `/usr/bin/python3 -I -c`, garde `USD/h` (`SEC-P5-01`), sonde `x86_64`/`aarch64` (CUDA refusé *fail-closed* sur `aarch64` -> `--fallback-cpu`) et `io_backend_mode`.
- **Périmètre `CPU/` (`ISS-03a`)** : seuls les algorithmes Go natifs `CGO_ENABLED=0` de FibCalc v6.0.0 (`fast`, `matrix`, `all`) sont pris en charge (`fft`, `gmp`, `--with-gmp` rejetés en `ExitUsage = 2`).
- **AVERTISSEMENT — Résiliation manuelle de la VM fournisseur** : `FibColab` n'appelle **aucune API cloud** de fournisseur externe (Lambda, RunPod, Vast, AWS, GCP, etc.). En fin d'exécution ou en cas d'échec, `FibColab` purge `/dev/shm/<run_id>` et le spill distant (`D-08`) et émet `teardown_notice`, mais **l'opérateur doit arrêter ou résilier manuellement la VM dans la console du fournisseur** pour stopper la facturation horaire USD.

---

## Portes qualité locales (`0 CU / 0 USD`) et fumées opt-in

- **Windows PowerShell 5.1** :
  ```powershell
  powershell -NoProfile -ExecutionPolicy Bypass -File scripts\check.ps1
  powershell -NoProfile -ExecutionPolicy Bypass -File scripts\check.ps1 -CoverageOnly
  ```
- **Linux / WSL2 Ubuntu** :
  ```bash
  bash scripts/check.sh
  # Cibles Makefile : build, build-linux-arm64, build-win, build-all, check, test,
  # coverage-check, fuzz-smoke, lint, vuln, vulncheck, format, stats, clean, help
  make check
  make fuzz-smoke
  ```
- **Fumées distantes réelles opt-in** (`exit 2` par défaut sans opt-in) :
  ```bash
  # Google Colab (plafond serré --max-cu 0.35 sur L4)
  FIBCOLAB_LIVE_CU=1 bash scripts/remote_smoke_optin.sh

  # VM GPU OpenSSH (pré-vol 0 USD --dry-run puis cross-verify 1M plafonné --max-usd 0.50)
  FIBCOLAB_LIVE_SSH=1 FIBCOLAB_SSH_HOST=<host> FIBCOLAB_SSH_USER=<user> \
    FIBCOLAB_SSH_KEY=~/.ssh/id_ed25519 FIBCOLAB_HOURLY_RATE_USD=1.50 \
    bash scripts/ssh_smoke_optin.sh
  ```

---

## Documentation et références (`Colab/`)

- **Architecture & DAG `9/10/5`** : [`docs/ARCH.md`](docs/ARCH.md)
- **Contrats CLI, `ARC-07`, `13` `error_code` & JSON `fibcolab-v1`** : [`docs/CONTRACTS.md`](docs/CONTRACTS.md)
- **Runbook opérateur Colab & SSH** : [`docs/OPERATIONS.md`](docs/OPERATIONS.md)
- **Sécurité & modèle de menace (`SEC-COL-01..06`, `SEC-EXEC-01`, `SEC-P5-01`)** : [`docs/SECURITY.md`](docs/SECURITY.md)
- **Tests, couverture, `7` fuzzers `0-dep` & fumées** : [`docs/TESTING.md`](docs/TESTING.md)
- **Journal des versions & licence** : [`CHANGELOG.md`](CHANGELOG.md) · [`LICENSE`](LICENSE) (Apache-2.0)
- **Notebook compagnon & scripts opt-in** : [`notebooks/fibcolab_ondemand.ipynb`](notebooks/fibcolab_ondemand.ipynb) · [`scripts/remote_smoke_optin.sh`](scripts/remote_smoke_optin.sh) · [`scripts/ssh_smoke_optin.sh`](scripts/ssh_smoke_optin.sh)
- **Monorepo `Fib`** : [`../README.md`](../README.md) · [`../Docs/SAD.md`](../Docs/SAD.md) · [`../CPU/README.md`](../CPU/README.md) · [`../GPU/README.md`](../GPU/README.md) · [`../Cockpit/README.md`](../Cockpit/README.md)

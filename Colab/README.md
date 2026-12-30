# `FibColab` (`Colab/`) — Orchestrateur Google Colab & VMs GPU SSH à la demande

`FibColab` (`module github.com/agbruneau/Fib/Colab`, Go `1.26.1`, `0` dépendance tierce Go, `0` `go.sum`) pilote en boîte noire les binaires compilés de [`../CPU/`](../CPU/README.md) (`fibcalc`) et [`../GPU/`](../GPU/README.md) (`fibtitan`, `fibtitan-cuda`, `fibtitan-cpu`) sur une VM Google Colab éphémère (`--provider colab`, défaut) ou sur une VM GPU NVMe distante via OpenSSH (`--provider ssh`, `0` dépendance Go tierce), sans aucun import Go croisé ni couplage dans `CPU/` ou `GPU/`.

> **Politique `0 CU / 0 USD` par défaut** : toute allocation de VM Colab exige `--yes-spend-cu` (`--max-cu` défaut `10.0`, `--timeout <= 50m`) ; toute connexion SSH payante (`--provider ssh`) exige `--yes-spend-usd`, `--hourly-rate-usd > 0`, `--max-usd` (défaut `5.00`, borné `(0, 100.0]`), `--timeout <= 12h` par calcul/palier et `--campaign-timeout <= 24h`. Purge distante `/dev/shm` + `<work_dir>/<run_id>` garantie (`D-08`). **`100 %` des tests automatisés et portes locales consomment `0 CU / 0 USD`.**

## Prérequis (`0 CU`)

1. **Go `>= 1.26.1`** (local Windows ou WSL2 Ubuntu) + compilateur C (`gcc`/`clang`, `CGO_ENABLED=1`) pour `-race` dans les portes qualité ; outils épinglés dans [`scripts/tools.env`](scripts/tools.env) (`golangci-lint@v2.15.0`, `govulncheck@v1.7.0`).
2. **`google-colab-cli` (`>= 0.8.1`)** dans WSL2/Linux (`~/.local/bin/colab`, résolu automatiquement sans shell via `FIBCOLAB_COLAB_BIN` ou `wsl.exe -e /usr/bin/printenv HOME` + `/usr/bin/test -x`).
3. **Authentification ADC** avec les 4 scopes requis (pour `--provider colab`) :
   ```bash
   gcloud auth application-default login \
     --scopes=openid,https://www.googleapis.com/auth/cloud-platform,https://www.googleapis.com/auth/userinfo.email,https://www.googleapis.com/auth/colaboratory
   ```
4. **Client OpenSSH (`ssh`)** (optionnel, requis uniquement pour `--provider ssh`, résolu automatiquement sans shell ou via `FIBCOLAB_SSH_BIN`).

## Commandes principales

| Commande | Coût CU | Usage |
|---|---:|---|
| `fibcolab auth-check [--json]` | `0 CU` | Vérifie `colab version`, `whoami` (4 scopes ADC), `usage` et les sessions actives/orphelines. |
| `fibcolab plan <N> [--sequence fib\|lucas\|pair] --gpu-profile L4 [--mode gpu\|cpu\|cross-verify] [--json]` | `0 CU` | Calcule le dimensionnement exact 128 bits (`bitlen`, `limbs`, `lucas_bitlen`, `S_FIBC`/`S_LUCC`), le régime `R0..R3`, la faisabilité et le pire cas CU. |
| `fibcolab probe --gpu L4 --yes-spend-cu [--max-cu 0.5] [--json]` | Opt-in | Sonde matériel/toolchain/FS réels sur la VM puis stoppe la session. |
| `fibcolab run <N> [--sequence fib\|lucas\|pair] --gpu L4 [--mode gpu\|cpu] --yes-spend-cu [flags]` | Opt-in | Compile localement (`linux/amd64` sur Colab, ou `linux/arm64` sur `--provider ssh` ARM64), déploie, signe `TitanCert v1.1`/`v1.2` Ed25519 en `/dev/shm` (`0600`), vérifie localement et libère la VM. |
| `fibcolab cross-verify <N> [--sequence fib\|lucas\|pair] --gpu L4 [--merkle-chunk 16M] [--remote-fibc-verify] --yes-spend-cu [flags]` | Opt-in | Exécute `fibcalc` (`CPU/`) et `fibtitan` (`GPU/`) sur la même VM, compare les certificats `TitanCert v1.1`/`v1.2` (`fibcalc -compare-cert`, y compris `lucc_sha256` et l'identité de Pell) et optionnellement les `.fibc`/`.lucc` en 2 passes séquentielles. |
| `fibcolab campaign --provider ssh [--sequence fib\|lucas\|pair] --profile B [--steps ...] [--dry-run] --yes-spend-usd [flags]` | Opt-in (`0 USD` en `--dry-run`) | Orchestre `fibtitan campaign` sur une VM GPU NVMe (`x86_64` ou `aarch64`, `--timeout <= 12h` par palier, `--campaign-timeout <= 24h`, `--remote-work-dir` défaut `/var/tmp/fibcolab`), rapatrie `campaign_report.json` et `TitanCert v1.1`/`v1.2` (`<= 4 KiB` en `fib`/`lucas`, `<= 6 KiB` en `pair`, `0` `.fibc`/`.lucc` WAN), re-vérifie Ed25519 et applique `D-08`. |
| `fibcolab session <up\|status\|url\|stop> [-s <nom>] [flags]` | Opt-in (`up`) / `0 CU` | Gère une session réutilisable bornée par `--ttl <= 50m`. |
| `fibcolab stop <-s <nom\|endpoint> \| --orphans \| --all>` | `0 CU` | Libère une session, les orphelins suivis dans `leases.json` (`[?] <endpoint>`) ou toutes les sessions actives. |
| `fibcolab version` / `fibcolab help` | `0 CU` | Affiche la version compilée (`-v`/`--version`) ou l'aide CLI (`-h`/`--help`). |

## Exemples rapides

```bash
# 1. Contrôle hors-ligne et authentification (0 CU)
fibcolab auth-check --json
fibcolab plan 10B --gpu-profile L4 --mode cross-verify --json

# 2. Certification croisée CPU x GPU sur L4 (0 octet .fibc/.lucc sur disque, TitanCert v1.1/v1.2 + Merkle 16M + Ed25519)
fibcolab cross-verify 10B --gpu L4 --merkle-chunk 16M --challenge-primes 32 \
  --yes-spend-cu --max-cu 10.0 --cert-out colab_10b.cert.json --report-out colab_10b.report.json --json

# 2b. Certification croisée Lucas L(N) ou paire (F(N), L(N)) (LUCC v1 + TitanCert v1.2)
fibcolab cross-verify 10B --sequence pair --gpu L4 --merkle-chunk 16M --challenge-primes 32 \
  --yes-spend-cu --max-cu 10.0 --cert-out colab_10b_pair.cert.json --json

# 3. Libération des sessions orphelines éventuelles (0 CU)
fibcolab stop --orphans

# 4. Transport SSH générique vers une VM GPU NVMe (Profil B, sans plafond 50m ni 2T, opt-in USD/h)
fibcolab campaign --provider ssh --profile B \
  --ssh-host gpu-nvme.example.internal --ssh-user ubuntu --ssh-key ~/.ssh/id_ed25519 \
  --remote-work-dir /var/tmp/fibcolab --hourly-rate-usd 2.50 --max-usd 25.0 --yes-spend-usd \
  --timeout 6h --campaign-timeout 24h --out-dir ./campaign_profile_b --json
```

## Transport SSH générique (`--provider ssh`), garde FinOps `USD/h` & résiliation fournisseur

- **Options OpenSSH durcies (`0` dépendance Go, `0` shell local)** : `-F none`, `-T`, `-p <port>`, `-i <key>`, `BatchMode=yes`, `StrictHostKeyChecking=yes`, `IdentitiesOnly=yes`, `ConnectTimeout=15`, `ServerAliveInterval=30`, `ServerAliveCountMax=3`, `LogLevel=ERROR`, `ClearAllForwardings=yes`, `PermitLocalCommand=no`, `--`, suivies de l'amorce distante constante `/usr/bin/python3 -I -c <bootstrap>` (`--ssh-known-hosts` optionnel ; validation regex stricte refusant tout préfixe `-`).
- **Garde FinOps `USD/h` *fail-closed* (`SEC-P5-01`)** : `--yes-spend-usd` obligatoire, `--hourly-rate-usd > 0`, `--max-usd` défaut `5.00` borné dans `(0, 100.0]`, `--timeout <= 12h` par calcul/palier, `--campaign-timeout <= 24h` (`effective_timeout = min(sum(step_timeouts), campaign_timeout)` + `45s` de démarrage). Sur `--provider colab`, `--timeout <= 50m` et `N < 2T` restent strictement inchangés.
- **Reprise, architecture et backend I/O** : sonde automatique `uname -m` (`x86_64`/`aarch64`, cross-build `linux/amd64` ou `linux/arm64`) et `fibtitan doctor --spill-dir <work_dir> --json` (`io_backend_mode` journalisé, avertissement si `buffered_fadvise`), reprise `--checkpoint-policy auto` / `--resume` sur `--remote-work-dir` (`/var/tmp/fibcolab`, rejet `vfat`/`fuse.drivefs`/`/mnt/g`), `shred`/`unlink` de `/dev/shm/<run_id>` garanti.
- **AVERTISSEMENT — Résiliation manuelle de la VM fournisseur** : `FibColab` n'appelle **aucune API cloud** de fournisseur externe (Lambda, RunPod, Vast, AWS, GCP, etc.). En fin d'exécution ou en cas d'échec, `FibColab` purge `/dev/shm/<run_id>` et le spill distant (`D-08`) et affiche un rappel explicite (`teardown_notice`), mais **l'opérateur doit impérativement arrêter ou résilier manuellement la VM dans la console du fournisseur** pour stopper la facturation horaire USD.

## Barèmes CU/h, sélection du meilleur GPU (`--gpu best`), repli et périmètre (`budget.go`)

- **Barèmes mesurés (`RateVersion = "2026-12-23"`)** : `L4 = 3.09` CU/h (`RateL4CUHour`), `A100 = 13.10` CU/h (`RateA100CUHour`). Tout autre tier concret (`T4`, `G4`, `H100`, `none`) échoue en mode *fail-closed* sans `--burn-rate` explicite ni `--allow-unmeasured`.
- **Meilleur GPU sur demande (`--gpu best` / `--gpu auto`)** : balaie les accélérateurs en ordre décroissant `H100 -> G4 -> A100 (high-mem puis standard) -> L4 -> T4` en filtrant pré-vol selon `--max-cu` et la faisabilité RAM/disque, sans jamais envoyer `--high-mem` aux GPU à forme unique (`H100`, `G4`, `L4` — évite HTTP `400` sur `google-colab-cli 0.8.1`), en propageant `COLAB_CLI_ASSIGN_RETRIES` / `COLAB_CLI_RETRY_BACKOFF` / `COLAB_CLI_REQUEST_TIMEOUT` via `WSLENV` sous Windows 11, et en réconciliant/libérant tout runtime orphelin `[?]` après un HTTP `503` / timeout proxy 30 s.
- **Marge de démarrage VM (`DefaultProvisionOverhead = 45s`)** : ajoutée à `--timeout` dans le contrôle pré-vol `EstimatedMaxCU = rate * (timeout + 45s).Hours()`.
- **Chaîne de repli strictement décroissante (`descendingFallbackOrder`)** : `["H100", "G4", "A100", "L4", "T4", "none"]` (le repli sur quota ne monte jamais vers un GPU plus coûteux).
- **Périmètre `CPU/` sur Colab (`ISS-03a`)** : seuls les algorithmes Go natifs `CGO_ENABLED=0` de FibCalc v6.0.0 (`fast`, `matrix`, `all`) sont pris en charge (`--cpu-algo fft`, `--cpu-algo gmp` et `--with-gmp` sont rejetés en `ExitUsage = 2`).

## Portes qualité locales (`0 CU`)

- **Windows PowerShell 5.1** :
  ```powershell
  powershell -NoProfile -ExecutionPolicy Bypass -File scripts\check.ps1
  ```
- **Linux / WSL2 Ubuntu** :
  ```bash
  bash scripts/check.sh
  # Ou via Makefile (cibles : build, build-win, check, test, lint, vuln, vulncheck, clean, help) :
  make check
  ```
- **Fumée distante Colab réelle opt-in (plafond serré `--max-cu 0.35` sur `L4`)** :
  ```bash
  FIBCOLAB_LIVE_CU=1 bash scripts/remote_smoke_optin.sh
  ```
- **Fumée SSH distante réelle opt-in (plafond serré `--max-usd 0.50`, `exit 2` sans `FIBCOLAB_LIVE_SSH=1`)** :
  ```bash
  FIBCOLAB_LIVE_SSH=1 FIBCOLAB_SSH_HOST=<host> FIBCOLAB_SSH_USER=<user> \
    FIBCOLAB_SSH_KEY=~/.ssh/id_ed25519 FIBCOLAB_HOURLY_RATE_USD=1.50 \
    bash scripts/ssh_smoke_optin.sh
  ```

## Références

- Guide du monorepo `Fib` : [`../README.md`](../README.md)
- Scripts opt-in (`0 CU / 0 USD` hors opt-in) : [`scripts/remote_smoke_optin.sh`](scripts/remote_smoke_optin.sh) · [`scripts/ssh_smoke_optin.sh`](scripts/ssh_smoke_optin.sh)
- Notebook compagnon : [notebooks/fibcolab_ondemand.ipynb](notebooks/fibcolab_ondemand.ipynb)
- Moteurs pilotés en boîte noire : [CPU/README.md](../CPU/README.md) · [GPU/README.md](../GPU/README.md)

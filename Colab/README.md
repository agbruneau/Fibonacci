# `FibColab` (`Colab/`) — Orchestrateur Google Colab à la demande

`FibColab` (`module github.com/agbruneau/Fib/Colab`, Go `1.26.1`, `0` dépendance tierce Go, `0` `go.sum`) pilote en boîte noire les binaires compilés de [`../CPU/`](../CPU/README.md) (`fibcalc`) et [`../GPU/`](../GPU/README.md) (`fibtitan`, `fibtitan-cuda`, `fibtitan-cpu`) sur une VM Google Colab éphémère via `google-colab-cli`, sans aucun import Go croisé ni couplage dans `CPU/` ou `GPU/`.

> **Politique `0 CU` par défaut** : toute allocation de VM Colab exige `--yes-spend-cu` et respecte un plafond strict `--max-cu` (défaut `10.0`), un plafond proxy `--timeout <= 50m`, une purge distante `/tmp` + `/dev/shm` et un arrêt garanti (`colab stop` avec `3` tentatives + registre local `~/.config/fibcolab/leases.json`). **`100 %` des tests automatisés consomment `0 CU`.**

## Prérequis (`0 CU`)

1. **Go `>= 1.26.1`** (local Windows ou WSL2 Ubuntu).
2. **`google-colab-cli` (`>= 0.8.1`)** dans WSL2/Linux (`~/.local/bin/colab`, résolu automatiquement sans shell via `FIBCOLAB_COLAB_BIN` ou `wsl.exe -e /usr/bin/printenv HOME` + `/usr/bin/test -x`).
3. **Authentification ADC** avec les 4 scopes requis :
   ```bash
   gcloud auth application-default login \
     --scopes=openid,https://www.googleapis.com/auth/cloud-platform,https://www.googleapis.com/auth/userinfo.email,https://www.googleapis.com/auth/colaboratory
   ```

## Commandes principales

| Commande | Coût CU | Usage |
|---|---:|---|
| `fibcolab auth-check [--json]` | `0 CU` | Vérifie `colab version`, `whoami` (4 scopes ADC), `usage` et les sessions actives/orphelines. |
| `fibcolab plan <N> --gpu-profile L4 [--mode gpu\|cpu\|cross-verify] [--json]` | `0 CU` | Calcule le dimensionnement exact 128 bits (`bitlen`, `limbs`, `S_FIBC`), le régime `R0..R3`, la faisabilité et le pire cas CU. |
| `fibcolab probe --gpu L4 --yes-spend-cu [--max-cu 0.5] [--json]` | Opt-in | Sonde matériel/toolchain/FS réels sur la VM puis stoppe la session. |
| `fibcolab run <N> --gpu L4 [--mode gpu\|cpu] --yes-spend-cu [flags]` | Opt-in | Compile localement `linux/amd64`, déploie, signe `TitanCert v1.1` Ed25519 en `/dev/shm` (`0600`), vérifie localement et libère la VM. |
| `fibcolab cross-verify <N> --gpu L4 [--merkle-chunk 16M] [--remote-fibc-verify] --yes-spend-cu [flags]` | Opt-in | Exécute `fibcalc` (`CPU/`) et `fibtitan` (`GPU/`) sur la même VM, compare les certificats (`fibcalc -compare-cert`) et optionnellement les `.fibc` en 2 passes séquentielles. |
| `fibcolab session <up\|status\|url\|stop> [-s <nom>] [flags]` | Opt-in (`up`) / `0 CU` | Gère une session réutilisable bornée par `--ttl <= 50m`. |
| `fibcolab stop <-s <nom\|endpoint> \| --orphans \| --all>` | `0 CU` | Libère une session, les orphelins suivis dans `leases.json` (`[?] <endpoint>`) ou toutes les sessions actives. |

## Exemples rapides

```bash
# 1. Contrôle hors-ligne et authentification (0 CU)
fibcolab auth-check --json
fibcolab plan 10B --gpu-profile L4 --mode cross-verify --json

# 2. Certification croisée CPU x GPU sur L4 (0 octet .fibc sur disque, TitanCert v1.1 + Merkle 16M + Ed25519)
fibcolab cross-verify 10B --gpu L4 --merkle-chunk 16M --challenge-primes 32 \
  --yes-spend-cu --max-cu 10.0 --cert-out colab_10b.cert.json --report-out colab_10b.report.json --json

# 3. Libération des sessions orphelines éventuelles (0 CU)
fibcolab stop --orphans
```

## Barèmes CU/h, repli GPU et périmètre (`budget.go`)

- **Barèmes mesurés (`RateVersion = "2026-12-23"`)** : `L4 = 3.09` CU/h (`RateL4CUHour`), `A100 = 13.10` CU/h (`RateA100CUHour`). Tout autre tier (`T4`, `G4`, `H100`, `none`) échoue en mode *fail-closed* sans `--burn-rate` explicite.
- **Marge de démarrage VM (`DefaultProvisionOverhead = 45s`)** : ajoutée à `--timeout` dans le contrôle pré-vol `EstimatedMaxCU = rate * (timeout + 45s).Hours()`.
- **Chaîne de repli strictement décroissante (`descendingFallbackOrder`)** : `["H100", "G4", "A100", "L4", "T4", "none"]` (le repli sur quota ne monte jamais vers un GPU plus coûteux).
- **Périmètre `CPU/` sur Colab (`ISS-03a`)** : le mode `--with-gmp` est explicitement **hors périmètre** sur VM Google Colab (les algorithmes Go purs `CGO_ENABLED=0` `fast`, `matrix`, `fft`, `all` restent disponibles).

## Portes qualité locales (`0 CU`)

- **Windows PowerShell 5.1** :
  ```powershell
  powershell -NoProfile -ExecutionPolicy Bypass -File scripts\check.ps1
  ```
- **Linux / WSL2 Ubuntu** :
  ```bash
  bash scripts/check.sh
  ```
- **Fumée distante réelle opt-in (plafond serré `--max-cu 0.35` sur `L4`)** :
  ```bash
  FIBCOLAB_LIVE_CU=1 bash scripts/remote_smoke_optin.sh
  ```

## Références

- Spécification programme (monorepo) : [`../PRD.md`](../PRD.md)
- Plan d'implémentation programme : [`../PLAN.md`](../PLAN.md)
- Guide du monorepo `Fib` : [`../README.md`](../README.md)
- Notebook compagnon : [notebooks/fibcolab_ondemand.ipynb](notebooks/fibcolab_ondemand.ipynb)
- Moteurs pilotés en boîte noire : [CPU/README.md](../CPU/README.md) · [GPU/README.md](../GPU/README.md)

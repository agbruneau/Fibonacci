# Guide opérationnel et runbook — `FibColab` (`Colab/` — v1.0.0)

> **Politique `0 CU / 0 USD` par défaut** : aucune dépense Google Colab ni connexion SSH payante n'est déclenchée sans consentement explicite (`--yes-spend-cu` ou `--yes-spend-usd`) et plafond budgétaire borné.
> **Références liées** : [`README.md`](../README.md) · [`ARCH.md`](ARCH.md) · [`CONTRACTS.md`](CONTRACTS.md) · [`SECURITY.md`](SECURITY.md) · [`TESTING.md`](TESTING.md).

---

## 1. Prérequis et mise en route (`0 CU / 0 USD`)

### 1.1 Compilation locale

- **Linux / WSL2** :
  ```bash
  cd Colab
  make build          # build/fibcolab (linux hôte)
  make build-all      # linux hôte + linux/arm64 + windows/amd64
  ./build/fibcolab version --json
  ```
- **Windows PowerShell 5.1** :
  ```powershell
  Set-Location C:\Github\Fibonacci\Colab
  go build -ldflags="-s -w -X github.com/agbruneau/Fib/Colab/internal/cli.Version=1.0.0" -trimpath -o build\fibcolab.exe .\cmd\fibcolab
  .\build\fibcolab.exe version --json
  ```

### 1.2 Authentification Google Colab (`--provider colab`)

1. Installer `google-colab-cli >= 0.8.1` dans WSL2/Linux (`~/.local/bin/colab`, ou définir `FIBCOLAB_COLAB_BIN`). Les versions `< 0.8.1` échouent en mode *fail-closed* (`ERR_BINARY_MISSING`).
2. Authentifier Google Cloud ADC avec les **4 scopes exacts** :
   ```bash
   gcloud auth application-default login \
     --scopes=openid,https://www.googleapis.com/auth/cloud-platform,https://www.googleapis.com/auth/userinfo.email,https://www.googleapis.com/auth/colaboratory
   ```
3. Vérifier à `0 CU` :
   ```bash
   fibcolab auth-check --json
   ```
   Contrôler `ok: true`, `missing_scopes: []`, `usage_balance_cu` et l'absence de `orphan_sessions`.

### 1.3 Préparation OpenSSH (`--provider ssh`)

1. Vérifier que le client OpenSSH (`ssh`) est présent (ou définir `FIBCOLAB_SSH_BIN`).
2. Utiliser une clé privée dédiée en mode `0600` (sous PowerShell Windows, passer un chemin absolu comme `$HOME\.ssh\id_ed25519`).
3. Enregistrer au préalable l'empreinte d'hôte dans `known_hosts` (ou passer `--ssh-known-hosts <chemin>`) : `StrictHostKeyChecking=yes` et `BatchMode=yes` sont toujours actifs.
4. S'assurer que la VM cible dispose d'un système de fichiers local `ext4`/`xfs`/`nvme` sous `--remote-work-dir` (`/var/tmp/fibcolab` par défaut — jamais `/tmp`, `tmpfs`, `vfat` ni `fuse.drivefs`).

---

## 2. Gouvernance FinOps avant exécution

### 2.1 Mode Google Colab (`CU/h`)

- **Barèmes mesurés (`RateVersion = "2026-12-23"`)** : `L4 = 3.09 CU/h`, `A100 = 13.10 CU/h`, marge de démarrage `DefaultProvisionOverhead = 45s`, plancher de taux `MinRateFloor = 0.001`.
- **Tiers non mesurés (`T4`, `G4`, `H100`, `none`)** : rejetés *fail-closed* (`ERR_UNMEASURED_RANGE`) tant que l'opérateur ne fournit pas `--burn-rate <CU/h>` (taux observé) ou `--allow-unmeasured` (taux de référence conservateurs).
- **Sélection automatique `--gpu best` / `--gpu auto`** : parcourt `H100 -> G4 -> A100 (high-mem puis standard) -> L4 -> T4` en filtrant par faisabilité RAM/disque et `--max-cu` sans envoyer `--high-mem` sur `H100`/`G4`/`L4`. Ne jamais combiner `--burn-rate` avec `--gpu best` ou `--fallback-tier` (`ExitUsage = 2`).
- **Plafonds absolus Colab** : `--max-cu` dans `(0, 50.0]` (défaut `10.0`), `--timeout` et `--ttl` dans `(0, 50m]` (marge de `10m` avant la coupure proxy Colab `60m`), `N < 2T`.
- **Budget avec `--keep-session`** : le contrôle budgétaire évalue toujours `max(timeout, ttl) + 45s` (avec `ttl` défaut `max(timeout, 15m)` plafonné à `50m`).

### 2.2 Mode OpenSSH (`USD/h`)

- **Plafonds absolus SSH** : `--yes-spend-usd` obligatoire, `--hourly-rate-usd >= 0.001`, `--max-usd` dans `(0, 100.0]` (défaut `5.00`), `--timeout <= 12h` par calcul/palier, `--campaign-timeout <= 24h`, budget campagne basé sur `min(sum(step_timeouts), campaign_timeout) + 45s`.
- **Validation pré-vol gratuite** : toujours lancer `fibcolab plan ... --provider ssh` ou `fibcolab campaign --provider ssh --profile B --dry-run --json` (`0 USD`, projette `projected_tbw_gib` et vérifie `--max-tbw-gib`) avant toute connexion.

---

## 3. Procédures opérateur courantes

### 3.1 Dimensionnement hors-ligne (`0 CU / 0 USD`)

```bash
# Planification Fibonacci F(10B) ou paire (F(10B), L(10B))
fibcolab plan 10B --gpu-profile L4 --mode cross-verify --sequence pair --json

# Planification campagne SSH Profil B (0 USD)
fibcolab campaign --provider ssh --profile B --steps 1M,10B --dry-run --json
```

### 3.2 Sondage matériel distant (`probe`)

```bash
# Colab (plafond serré 0.5 CU)
fibcolab probe --gpu L4 --fallback-tier --yes-spend-cu --max-cu 0.5 --timeout 4m --json

# SSH (vérifie uname -m, nvcc, g++, readelf, io_backend_mode, work_fs_type)
fibcolab probe --provider ssh --ssh-host <host> --ssh-user ubuntu --ssh-key ~/.ssh/id_ed25519 \
  --remote-work-dir /var/tmp/fibcolab --yes-spend-usd --hourly-rate-usd 1.50 --max-usd 0.50 --timeout 5m --json
```

### 3.3 Calcul simple (`run`) et certification croisée (`cross-verify`)

```bash
# Certification croisée CPU x GPU (F(10B) + L(10B), TitanCert v1.2 + Merkle 16M + Ed25519)
fibcolab cross-verify 10B --sequence pair --gpu L4 --fallback-tier \
  --merkle-chunk 16M --challenge-primes 32 \
  --yes-spend-cu --max-cu 10.0 --timeout 20m \
  --cert-out colab_10b_pair.cert.json --report-out colab_10b_pair.report.json --json
```

- L'option `--remote-fibc-verify` exécute une seconde vérification binaire séquentielle sur la VM sans transférer de `.fibc`/`.lucc` sur le WAN.
- L'option `--pull-fibc <fichier>` (opt-in, plafonnée par `--max-pull-bytes 64M`) télécharge dans un fichier temporaire, vérifie localement de bout en bout (`LOCAL_FIBC_VERIFIED_END_TO_END`), puis publie atomiquement.

### 3.4 Campagne multi-paliers Out-of-Core sur VM SSH (`campaign`)

```bash
fibcolab campaign --provider ssh --profile B --sequence fib \
  --ssh-host gpu-nvme.example.internal --ssh-user ubuntu --ssh-key ~/.ssh/id_ed25519 \
  --remote-work-dir /var/tmp/fibcolab --checkpoint-policy auto \
  --hourly-rate-usd 2.50 --max-usd 25.0 --yes-spend-usd \
  --timeout 6h --campaign-timeout 24h --max-tbw-gib 2500 \
  --out-dir ./campaign_profile_b --report-out ./campaign_profile_b/summary.json --json
```

- Si un palier échoue en cours de campagne, `FibColab` rapatrie dans un contexte borné (`10s`) `campaign_report.json` et les certificats des paliers déjà validés, puis exécute la purge `D-08` et `/dev/shm`.

### 3.5 Sessions réutilisables Colab (`session`) et reprise OOC (`--resume`)

```bash
# Ouvrir une session Colab nommée (TTL <= 50m, --provider colab uniquement)
fibcolab session up -s bench-l4 --gpu L4 --ttl 30m --yes-spend-cu --max-cu 2.0 --json
fibcolab session status -s bench-l4 --json
fibcolab session url -s bench-l4 --json

# Réutiliser la session sans redéployer les binaires (cache SHA-256 + EnginesSHA256)
fibcolab run 10B -s bench-l4 --keep-session --ttl 30m --gpu L4 --yes-spend-cu --max-cu 2.0 --json

# Fermer explicitement la session (0 CU)
fibcolab session stop -s bench-l4 --json
```

Reprise d'un checkpoint Out-of-Core (`--provider ssh` ou session conservée, `--mode gpu` ou `cross-verify`) :
- **Reprise ciblée recommandée** : `--resume-run-id fibcolab-<id>` (réutilise `<work_dir>/fibcolab-<id>/ckpt` après contrôle `checkpoint.json` `target_n == N`).
- **Auto-découverte** : `--resume` nu recherche le dossier `<work_dir>/fibcolab-*/ckpt` le plus récent correspondant à `target_n` et échoue en pré-vol si aucun checkpoint compatible n'existe (sans créer de répertoire `ckpt` vide).

---

## 4. Gestion des incidents, orphelins et dépannage

| Symptôme / `error_code` | Cause probable | Action opérateur recommandée |
|---|---|---|
| `ERR_AUTH_COLAB` | Jeton ADC expiré ou scope manquant | Relancer `gcloud auth application-default login` avec les 4 scopes puis `fibcolab auth-check --json`. |
| `ERR_BINARY_MISSING` | `google-colab-cli` absent ou `< 0.8.1` | Mettre à jour `google-colab-cli >= 0.8.1` dans WSL2/Linux ou définir `FIBCOLAB_COLAB_BIN`. |
| `ERR_QUOTA_COLAB` / HTTP `503` | Pénurie GPU Colab ou timeout proxy | Ajouter `--fallback-tier` ou `--gpu best --allow-unmeasured` ; vérifier les orphelins via `fibcolab stop --orphans`. |
| Sessions `[?] <endpoint>` dans `auth-check` | Runtime provisionné après coupure réseau/proxy | Exécuter immédiatement `fibcolab stop --orphans` (ou `fibcolab stop --all` en urgence — `0 CU`). |
| `ERR_TOOLCHAIN_MISSING` sur `aarch64` | Tentative CUDA sur hôte ARM64 (`ErrCUDAAarch64Unsupported`) ou `readelf`/`g++` absent | Ajouter `--fallback-cpu` (compile `fibtitan-cpu` `armv8.2-a`) ou installer `g++`/`make`/`binutils` sur la VM. |
| Avertissement `io_backend_mode=buffered_fadvise` | `O_DIRECT` ou `io_uring` indisponible sur `--remote-work-dir` | Choisir un point de montage NVMe `ext4`/`xfs` natif (éviter `overlayfs`/FUSE) pour les campagnes Profil B. |
| `ERR_VERIFY_FAILED` (`exit 3`) | Divergence `CPU` × `GPU`, signature Ed25519 ou `(N, Sequence)` invalide | Considérer le run comme compromis/corrompu (`Sev1`), inspecter `comparison.diffs` dans le rapport JSON et ne pas publier le résultat. |

---

## 5. Résiliation manuelle des VMs SSH externes

> [!WARNING]
> **Rappel critique de facturation (`DefaultSSHTeardownNotice`)** : en `--provider ssh`, `FibColab` nettoie `/dev/shm/<run_id>` et `<remote-work-dir>/<run_id>` et retire le bail local dans `leases.json` une fois la purge confirmée, **mais n'arrête jamais la VM chez le fournisseur cloud**. Après chaque `probe`, `run`, `cross-verify`, `campaign` ou erreur sur `--provider ssh`, vérifier immédiatement la console du fournisseur (Lambda, RunPod, Vast, AWS, GCP, etc.) et résilier l'instance.

---

## 6. Fumées cloud opt-in et checklist de release `v1.0.0`

1. **Portes qualité locales (`0 CU / 0 USD`)** :
   - Windows : `powershell -NoProfile -ExecutionPolicy Bypass -File Colab\scripts\check.ps1`
   - WSL2/Linux : `bash Colab/scripts/check.sh` et `make -C Colab fuzz-smoke`
   - Monorepo racine : `go run scripts/verify_docs.go --self-test` et `go run scripts/verify_invariants.go --module colab --self-test`
2. **Fumées réelles opt-in (manuelles uniquement)** :
   - Colab (`<= 0.35 CU`) : `FIBCOLAB_LIVE_CU=1 bash Colab/scripts/remote_smoke_optin.sh`
   - SSH (`<= 0.50 USD`) : `FIBCOLAB_LIVE_SSH=1 FIBCOLAB_SSH_HOST=... FIBCOLAB_SSH_USER=... FIBCOLAB_SSH_KEY=... FIBCOLAB_HOURLY_RATE_USD=... bash Colab/scripts/ssh_smoke_optin.sh`
3. **Publication d'étiquette scopée** : `git tag Colab/v1.0.0` (détecté automatiquement par `Colab/Makefile`, `Colab/scripts/check.ps1` et `Colab/scripts/check.sh`).

# Guide de configuration Google Colab et Antigravity (`agy`) pour `FibGPU`

Ce guide décrit la mise en place complète, reproductible et sans fuite de Compute Units (CU) des deux intégrations officielles `googlecolab` utilisées par [`FibGPU`](../README.md) sous Windows 11 + WSL Ubuntu 24.04 :

1. **`google-colab-cli`** + skill **`colab-operator`** dans WSL Ubuntu 24.04 (voie principale sans tête pour le provisioning VM, SSH-over-WebSocket sans PTY et les campagnes reproductibles).
2. **`colab-mcp`** côté Windows natif (`uvx` Windows dans `%USERPROFILE%\.gemini\config\mcp_config.json`) pour le prototypage interactif dans un notebook.

> **Rappel sécurité et budget (`0 CU` par défaut)** : `--target local` ne consomme aucune CU. Toute création de session Colab ou modification des justificatifs ADC / de `mcp_config.json` relève d'une porte à sens unique (*one-way door*, [`ADR-0001`](adr/0001-architecture.md) `D13`). Ne jamais créer `Fibonacci/.agents/skills.json` ni exposer les autres serveurs de `mcp_config.json`.

---

## 1. Prérequis et installation dans WSL Ubuntu 24.04

Dans WSL Ubuntu 24.04, `google-cloud-cli` (`gcloud`) est absent des dépôts Ubuntu par défaut : il doit être installé depuis le dépôt APT officiel de Google Cloud avec déarmorage non interactif de la clé GPG (`gpg --batch --yes --dearmor`). Installer ensuite `uv` et `google-colab-cli` :

```bash
# 1. Dépendances système et dépôt APT officiel Google Cloud
sudo apt-get update && sudo apt-get install -y openssh-client rsync curl apt-transport-https ca-certificates gnupg
curl -fsSL https://packages.cloud.google.com/apt/doc/apt-key.gpg \
  | sudo gpg --batch --yes --dearmor -o /usr/share/keyrings/cloud.google.gpg
echo "deb [signed-by=/usr/share/keyrings/cloud.google.gpg] https://packages.cloud.google.com/apt cloud-sdk main" \
  | sudo tee /etc/apt/sources.list.d/google-cloud-sdk.list >/dev/null
sudo apt-get update && sudo apt-get install -y google-cloud-cli

# 2. Installer uv (si absent) puis google-colab-cli
curl -LsSf https://astral.sh/uv/install.sh | sh
export PATH="$HOME/.local/bin:$PATH"
uv tool install google-colab-cli
uv tool update-shell

# 3. Garantir la résolution de `colab` dans les appels non interactifs `wsl -e bash -lc '...'`
# Note : `bash -lc` lit ~/.bash_profile ou ~/.bash_login avant ~/.profile s'ils existent.
LOGIN_RC="$HOME/.profile"
[ -f "$HOME/.bash_profile" ] && LOGIN_RC="$HOME/.bash_profile"
grep -qxF 'export PATH="$HOME/.local/bin:$PATH"' "$LOGIN_RC" \
  || echo 'export PATH="$HOME/.local/bin:$PATH"' >> "$LOGIN_RC"
```

Vérifier l'installation (`0 CU`) :

```bash
bash -lc 'which colab && colab version'
```

---

## 2. Clé SSH `ed25519` obligatoire

Le serveur Colab lit la clé publique transmise dans l'en-tête WebSocket `X-Colab-Ssh-Pubkey` et n'accepte **que `ssh-ed25519` ou `ecdsa-sha2-nistp{256,384,521}`**. Toute clé `ssh-rsa` est rejetée en **HTTP 400** (`unsupported key type`), et `colab ssh` n'auto-sélectionne jamais `id_rsa`.

```bash
mkdir -p ~/.ssh && chmod 700 ~/.ssh
ssh-keygen -t ed25519 -N "" -f ~/.ssh/id_ed25519 -C "fibgpu-wsl-colab"
chmod 600 ~/.ssh/id_ed25519
chmod 644 ~/.ssh/id_ed25519.pub
```

---

## 3. Authentification ADC sans tête (`--auth=adc`, 4 scopes exacts)

Par défaut, `colab` utilise `--auth=oauth2`, qui tente d'accéder au trousseau D-Bus (`keyring` / `SecretService`, délai `KEYRING_TIMEOUT_SECONDS = 30.0` s) et bloque en WSL sans environnement de bureau. En exécution sans tête, utiliser exclusivement `--auth=adc` placé **avant** la sous-commande.

Exécuter manuellement cette étape humaine (`one-way door`) dans WSL Ubuntu 24.04 (ajouter `--no-launch-browser` si WSL n'ouvre pas le navigateur Windows) :

```bash
gcloud auth application-default login \
  --scopes=openid,https://www.googleapis.com/auth/cloud-platform,https://www.googleapis.com/auth/userinfo.email,https://www.googleapis.com/auth/colaboratory
```

Règles critiques vérifiées dans `colab_cli/auth.py` (`EXT-02`) :
- **Pourquoi ces 4 scopes** : `colaboratory` et `userinfo.email` sont exigés par le backend Colab (sinon HTTP 401/403) ; `openid` et `cloud-platform` sont exigés par `gcloud` lors de l'émission ADC utilisateur (qui ignore `scopes=` de `google.auth.default()` et lève `NotImplementedError` sur `with_scopes`).
- **Placement de `--auth=adc` et `--config`** : ce sont des options globales du groupe racine Typer ; elles doivent toujours précéder la sous-commande (`colab --auth=adc --config /tmp/agent.json sessions`).
- **Ne pas confondre avec `colab auth`** : `colab auth [-s NAME]` injecte des justificatifs *dans le noyau distant* et exige un TTY humain ; il ne répare jamais un HTTP 401/403 du CLI.
- **Révocation** : `gcloud auth application-default revoke` (`colab --auth=adc logout` ne supprime pas les justificatifs ADC).

### Vérification en lecture seule (`0 CU`) depuis Windows PowerShell 5.1

En PowerShell 5.1, ne jamais utiliser `&&` ni `||` ; vérifier `$LASTEXITCODE` après chaque commande :

```powershell
wsl -e bash -lc 'colab --auth=adc whoami'; if ($LASTEXITCODE -ne 0) { throw "whoami failed" }
wsl -e bash -lc 'colab --auth=adc sessions'; if ($LASTEXITCODE -ne 0) { throw "sessions failed" }
wsl -e bash -lc 'colab --auth=adc usage'; if ($LASTEXITCODE -ne 0) { throw "usage failed" }
wsl -e bash -lc 'colab --auth=adc test-public-api'; if ($LASTEXITCODE -ne 0) { throw "test-public-api failed" }
```

---

## 4. Export et installation du skill `colab-operator` dans Antigravity

Antigravity découvre les skills à deux niveaux :
- **Portée projet (versionnée)** : `FibGPU/.agents/skills/colab-operator/SKILL.md` (actif lorsque le répertoire de travail de session est sous `FibGPU/`).
- **Portée globale (Windows App, IDE et CLI)** : `%USERPROFILE%\.gemini\config\skills\colab-operator\SKILL.md` (ex. `C:\Users\<user>\.gemini\config\skills\colab-operator\SKILL.md`), ou `~/.gemini/config/skills/colab-operator/SKILL.md` sous Linux/WSL.

> **Piège PowerShell 5.1 (`IA-R5`)** : ne **jamais** utiliser `Set-Content -Encoding UTF8` sous Windows PowerShell 5.1, car il écrit un BOM UTF-8 (`EF BB BF`) + CRLF qui invalide le frontmatter YAML `---` au premier octet. Utiliser impérativement l'une des deux options ci-dessous (UTF-8 sans BOM + LF `\n`), puis ajouter la section `## Windows 11 + WSL Execution Rules`.

### Option 1 (recommandée) — Écriture atomique via `wsl --cd` (UTF-8 sans BOM, LF)

```powershell
$winSkillDir = Join-Path $env:USERPROFILE '.gemini\config\skills\colab-operator'
New-Item -ItemType Directory -Force -Path $winSkillDir | Out-Null
wsl --cd $winSkillDir -e bash -lc 'colab skill > SKILL.md.tmp && mv SKILL.md.tmp SKILL.md || { rm -f SKILL.md.tmp; exit 1; }'
if ($LASTEXITCODE -ne 0) { throw "colab skill export failed ($LASTEXITCODE)" }
```

### Option 2 — PowerShell 5.1 natif (UTF-8 sans BOM, LF)

```powershell
$skillDir = Join-Path $env:USERPROFILE '.gemini\config\skills\colab-operator'
New-Item -ItemType Directory -Force -Path $skillDir | Out-Null
$skillPath = Join-Path $skillDir 'SKILL.md'
[Console]::OutputEncoding = [System.Text.UTF8Encoding]::new($false)
$OutputEncoding = [System.Text.UTF8Encoding]::new($false)
$raw = (wsl -e bash -lc 'colab skill') -join "`n"
if ($LASTEXITCODE -ne 0) { throw "colab skill failed ($LASTEXITCODE)" }
[System.IO.File]::WriteAllText($skillPath, $raw + "`n", [System.Text.UTF8Encoding]::new($false))
```

*(Adapter la destination vers `FibGPU\.agents\skills\colab-operator\SKILL.md` pour l'installation en portée projet, sans jamais créer `Fibonacci/.agents/skills.json`.)*

### Enrichissement obligatoire : `## Windows 11 + WSL Execution Rules`

La section suivante doit figurer à la fin de `SKILL.md` (déjà versionnée dans `FibGPU/.agents/skills/colab-operator/SKILL.md`) :

1. Toujours invoquer `colab` dans WSL (`wsl -e bash -lc 'colab --auth=adc <subcommand> ...'`) ; ne jamais appeler `colab` nativement dans PowerShell 5.1 ni chaîner par `&&`/`||`.
2. Toujours placer `--auth=adc` **avant** la sous-commande, nommer chaque session (`-s <name>`), passer `--timeout 0` (ou un entier positif) uniquement sur `colab exec`/`run` (jamais sur `colab ssh`, qui ne supporte pas `--timeout` et utilise `COLAB_CLI_REQUEST_TIMEOUT` + le délai Go), et rediriger `</dev/null` sur les appels `colab ssh -s <name> -- <cmd>` sans `stdin`.
3. Isoler les agents parallèles via `--config /tmp/colab-<id>.json` (placé avant la sous-commande).
4. Toujours libérer chaque session créée (`colab --auth=adc stop -s <name>` ou `stop --all`) en fin de tâche ou sur erreur.
5. Ne jamais lancer de commande TTY interactive depuis un agent (`colab repl`, `colab ssh` sans `-- CMD`, `colab auth`, `colab drivemount`).

---

## 5. Configuration Windows natif de `colab-mcp` (`%USERPROFILE%\.gemini\config\mcp_config.json`)

`colab-mcp` doit être exécuté côté **Windows natif** via `uvx` Windows (`winget install astral-sh.uv`), et non dans WSL :
- `open_colab_browser_connection` (`src/colab_mcp/session.py`) appelle `webbrowser.open_new(...)`, qui ouvre le navigateur Windows déjà authentifié ;
- `ColabWebSocketServer` (`src/colab_mcp/websocket_server.py`) écoute `ws://localhost:<port>` avec origines autorisées `https://colab.research.google.com` et `https://colab.google.com`, évitant tout écart de loopback WSL2.

Fusionner **uniquement** la clé `"colab-mcp"` dans `"mcpServers"` de `%USERPROFILE%\.gemini\config\mcp_config.json` (par ex. `C:\Users\<user>\.gemini\config\mcp_config.json`), en préservant intégralement tous les autres serveurs et secrets existants :

```json
{
  "mcpServers": {
    "colab-mcp": {
      "command": "uvx",
      "args": [
        "git+https://github.com/googlecolab/colab-mcp"
      ]
    }
  }
}
```

> **Piège de schéma confirmé (`EXT-03`)** : ne **pas** copier `"timeout": 30000` depuis le `README.md` de `colab-mcp` (champ en millisecondes propre à Gemini CLI) : cela couperait la fenêtre de connexion navigateur de `60 s` (`UI_CONNECTION_TIMEOUT = 60.0`). Laisser Antigravity utiliser ses défauts (`timeoutSeconds`: `300 s` connexion / `180 s` appel outil). Une seule connexion navigateur est autorisée à la fois (`asyncio.Lock` -> WebSocket `1013 Server is busy`).

### Contrôle final (`0 CU`, zéro fuite de secret)

```powershell
.\build\fibgpu.exe colab doctor --check-mcp; if ($LASTEXITCODE -ne 0) { throw "doctor failed" }
.\build\fibgpu.exe colab doctor --check-mcp --json; if ($LASTEXITCODE -ne 0) { throw "doctor json failed" }
```

En environnement WSL/Linux seul :

```bash
./build/fibgpu colab doctor
```

---

## 6. Tableau des verdicts de reconfirmation `EXT-02` et `EXT-03` (`T03`)

| ID | Sujet vérifié | Source / commande inspectée | Verdict exact reconfirmé (`T03`) | Statut |
|---|---|---|---|---|
| **`EXT-02.1`** | Installation & version `google-colab-cli` | `uv tool install google-colab-cli`, `colab version` | Version **`0.8.1`** installée dans `~/.local/bin/colab`. Attention : `version` est une sous-commande (`colab version`), pas `--version`. | Confirmé |
| **`EXT-02.2`** | Sous-commandes & placement drapeaux | `colab --help`, `colab <subcmd> --help`, `colab_cli/cli.py` | Sous-commandes exactes confirmées : `skill`, `whoami`, `sessions`, `status`, `usage`, `test-public-api`, `new`, `ssh`, `exec`, `run`, `stop --all`, `stop -s`. `--auth=adc` et `--config PATH` sont sur le callback racine Typer : ils doivent précéder la sous-commande. Aucune variable d'environnement pour `--config`. | Confirmé |
| **`EXT-02.3`** | `--timeout` sur `exec`/`run` vs `ssh` | `commands/ssh.py`, `commands/execution.py`, `commands/run.py`, `client.py` | `--timeout <float>` (`0` pour illimité, défaut `30.0`) existe **uniquement** sur `exec` et `run`. `colab ssh` rejette `--timeout` ; le provisioning HTTP lit `COLAB_CLI_REQUEST_TIMEOUT` (en secondes) dans `client.py`. | Confirmé |
| **`EXT-02.4`** | Code de sortie `status`/`sessions` sans ADC ou à 0 session | `colab --auth=adc status`, `sessions`, `common.py` L144-148 | Sans session locale, `status` et `sessions` retournent **exit `0`**. **Divergence détectée et gardée (`IA-R5`)** : lorsque le store local est vide et que ADC manque, `sync_sessions()` intercepte `SystemExit` et sort tout de même en **`0`** en imprimant `No valid default credentials found` sur `stderr` ; `internal/colab/errors.go` (`classifyExitZeroStderrAuth`) détecte ce motif sur `stderr` même à `exit 0`. | Confirmé (écart gardé) |
| **`EXT-02.5`** | Comportement `--high-mem` | `client.py` L97-115, `commands/session.py` L219-224 | `HIGH_MEM_ONLY_ACCELERATORS` = `{L4, V5E1, V6E1}` (et non `G4` ni `H100`). Sur `L4`, `--high-mem` émet un avertissement sur `stderr` et retombe sur `Shape.STANDARD`. | Confirmé |
| **`EXT-02.6`** | Formats `whoami`, `sessions` (`[?]`), `usage` et `stop --all` | `utility.py`, `session.py`, `consumption.py` | `whoami` affiche `Auth provider`, `Email`, `Audience`, `Expires in` et `Scopes:` (`- <scope>`). `sessions` affiche `[name] endpoint \| Hardware: ... \| Shape: ... \| Variant: ...` avec `[?]` pour les orphelins. `usage` affiche le **solde restant** (`Current balance: X compute units`), donc `cu_delta = max(0, before - after) >= 0`. **`stop --all` ne libère pas les orphelins `[?]`**, exigeant `stop -s <endpoint>` en boucle puis revérification `sessions`. | Confirmé |
| **`EXT-02.7`** | `X-Colab-Ssh-Pubkey`, `KEYRING_TIMEOUT_SECONDS`, jeton proxy & flux SSH non-PTY | `auth.py`, `common.py`, `commands/ssh.py`, `cli.py`, `scripts/check-colab-smoke.sh` | `X-Colab-Ssh-Pubkey` n'accepte que `ed25519`/`ecdsa` (`ssh-rsa` rejeté HTTP 400 ; `id_rsa` non auto-sélectionnée). `KEYRING_TIMEOUT_SECONDS = 30.0`. Expiration proxy ~`3600 s` rafraîchie sous `5 min`. En `colab ssh -s <name> -- <cmd>`, `ssh` reçoit `-T` dès que `stdin` ou `stdout` n'est pas un TTY et le bandeau `auto_update` est coupé (flux brut non-PTY). Validé en réel sur VM Colab (`FM-22` `scripts/check-colab-smoke.sh` PASS sur CPU, campagne `T4`/`L4`/`A100` + export streamé `100M` `.fibc.zst` validé, conversion `wslpath -u` pour `--colab-config`). | Validé (source + VM live) |
| **`EXT-03.1`** | `colab-mcp` architecture & contraintes | Clone temporaire `googlecolab/colab-mcp` `v1.0.1` (`pyproject.toml`, `session.py`, `websocket_server.py`) | Requiert Python `>= 3.13`, expose `open_colab_browser_connection`, attend `UI_CONNECTION_TIMEOUT = 60.0` s, envoie `notifications/tools/list_changed`, ouvre `webbrowser.open_new(...)`, écoute `ws://localhost:<port>` avec verrou `asyncio.Lock` renvoyant WebSocket `1013 Server is busy` à toute 2e connexion. | Confirmé |
| **`EXT-03.2`** | Antigravity CLI (`agy`) et contrôle `colab-mcp` sous Windows 11 | `build\fibgpu.exe colab doctor --check-mcp` (`FM-15`) | Vérifié sur poste Windows 11 natif : `fibgpu.exe colab doctor --check-mcp` **PASS (`7/7 OK`)**, lecture isolée de `mcpServers.colab-mcp` sans fuite de secret, et interop WSL `cmd.exe`/`wslpath` couverte par `internal/colab/doctor_test.go`. | Validé sur poste Windows 11 |

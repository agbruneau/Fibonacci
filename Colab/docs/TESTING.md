# Stratégie de test et de qualification — `FibColab` (`Colab/` — v1.0.0)

> **Politique `0 CU / 0 USD` absolue** : `100 %` des tests automatisés, fuzzers, invariants AST et portes locales (`scripts/check.ps1`, `scripts/check.sh`, `make check`, `make fuzz-smoke`) s'exécutent hors-ligne sans aucune dépense Google Colab ni connexion SSH payante.
> **Références liées** : [`README.md`](../README.md) · [`ARCH.md`](ARCH.md) · [`CONTRACTS.md`](CONTRACTS.md) · [`OPERATIONS.md`](OPERATIONS.md) · [`SECURITY.md`](SECURITY.md) · [`Makefile`](../Makefile).

---

## 1. Pyramide de vérification (`0 CU / 0 USD`)

| Étage | Mécanisme vérifié | Emplacement / Commande |
|---|---|---|
| **1. Portes statiques & AST** | Bijection DAG `9/10/5` + témoins négatifs ; `10` invariants dépôt + `--self-test` (`ZeroThirdPartyDeps`, `NoUnsafeImports`, `NoNolintOrTodoComments`, `NoShellInjection`, `NoNeighborModuleImports`, `ZeroCUAutomatedGates`, `MarkdownLinksValid`, `CoverageGateAndHygieneRules`) ; `go vet` multi-OS (`windows` + `linux`) ; `golangci-lint@v2.15.0` ; `govulncheck@v1.7.0` ; `python3 -m py_compile` sur `remote_agent.py`. | [`internal/arch_test.go`](../internal/arch_test.go), [`internal/invariants_test.go`](../internal/invariants_test.go), [`scripts/verify_invariants.go`](../../scripts/verify_invariants.go), [`scripts/verify_docs.go`](../../scripts/verify_docs.go) |
| **2. Tests unitaires & concurrence `-race`** | `go test -p=1 -race -shuffle=on -count=1 -covermode=atomic ./...` couvrant les 8 paquets de production (concurrence `LeaseStore`, sous-contextes `SessionLease.Release()`, budgets CU/USD/TTL, parseurs CLI/colab/SSH, cross-build `amd64`/`arm64`). | `make test` · `scripts/check.ps1` · `scripts/check.sh` |
| **3. Fuzzing natif `testing.F` (`7` cibles `0-dep`)** | Rejeu des graines dans `go test ./...` et campagnes de mutation via `make fuzz-smoke` (zéro dépendance tierce Go, `0 go.sum`). | `make fuzz-smoke` (`FUZZTIME=15s` par défaut) |
| **4. E2E local sur vrais binaires, smoke compilé & agent Python** | Exécution des vrais binaires `fibcalc` (`CPU/`) et `fibtitan` (`GPU/`) à travers `Orchestrator` + `FakeClient` (`F(0)`, `F(93)`, `F(94)`, `F(100 000)`, `fib`/`lucas`/`pair`, `TitanCert v1.1/v1.2`, Ed25519, `CompareCerts`, `campaign`, `0 o` résiduel `D-08`) ; smoke du binaire compilé `fibcolab` (`version`, `version --json`, `help`, `plan 10B pair --json`, `campaign --dry-run --json` + `4` témoins négatifs `exit 2`) ; exécution réelle Python 3 de `remote_agent.py`. | [`internal/orchestrator/local_e2e_test.go`](../internal/orchestrator/local_e2e_test.go), [`internal/colabcli/colabcli_test.go`](../internal/colabcli/colabcli_test.go), [`internal/colabcli/ssh_client_test.go`](../internal/colabcli/ssh_client_test.go), [`scripts/check.ps1`](../scripts/check.ps1), [`scripts/check.sh`](../scripts/check.sh) |
| **5. Fumées cloud réelles opt-in (hors portes)** | Validation bout-en-bout manuelle sur VM Google Colab (`<= 0.35 CU`) ou VM GPU SSH (`<= 0.50 USD`), bloquées par défaut en `exit 2` sans opt-in explicite. | [`scripts/remote_smoke_optin.sh`](../scripts/remote_smoke_optin.sh), [`scripts/ssh_smoke_optin.sh`](../scripts/ssh_smoke_optin.sh) |

---

## 2. Planchers de couverture bloquants et mesures v1.0.0 (`[MESURÉ]`)

Les portes [`scripts/check.ps1`](../scripts/check.ps1) et [`scripts/check.sh`](../scripts/check.sh) exécutent le profilage `-covermode=atomic` dans un répertoire temporaire purgé en `finally` / `trap EXIT` (`0` artefact résiduel dans `Colab/`). Mesures vérifiées le `2026-12-31` sous `go1.27.5` (`-race` activé) :

| Périmètre | Plancher bloquant | Cible v1.0.0 | Référence pré-v1.0.0 | Mesure v1.0.0 Windows | Mesure v1.0.0 WSL2 |
|---|---:|---:|---:|---:|---:|
| **Total module (`./...`)** | **`> 90,0 %` strict** | `>= 93,0 %` | `90,9 %` Win / `90,8 %` WSL2 | **`93,9 %`** | **`93,8 %`** |
| `internal/budget` | **`>= 95,0 %`** | `>= 98,0 %` | `98,8 %` | **`98,3 %`** | **`98,3 %`** |
| `internal/remoteprobe` | **`>= 95,0 %`** | `>= 98,0 %` | `99,7 %` | **`99,8 %`** | **`99,8 %`** |
| `internal/report` | **`>= 95,0 %`** | `>= 95,0 %` | `92,5 %` | **`97,6 %`** | **`95,7 %`** |
| `internal/cli` | — | `>= 94,0 %` | `92,2 %` | **`96,2 %`** | **`96,2 %`** |
| `internal/bundle` | — | `>= 92,0 %` | `86,8 %` Win / `86,4 %` WSL2 | **`93,6 %`** | **`93,0 %`** |
| `internal/orchestrator` | — | `>= 92,0 %` | `89,4 %` | **`92,8 %`** | **`92,8 %`** |
| `internal/colabcli` | — | `>= 92,0 %` | `89,0 %` Win / `88,9 %` WSL2 | **`92,0 %`** | **`91,7 %`** |
| `cmd/fibcolab` | — | `>= 75,0 %` | `75,0 %` (`main()` hors test) | **`75,0 %`** | **`75,0 %`** |

---

## 3. Cibles de fuzzing `testing.F` (`7` cibles `0-dep`)

`make fuzz-smoke` découvre automatiquement toute fonction `Fuzz*` dans `./...` (échoue si `0` cible est trouvée) et exécute la mutation sur chaque cible (`FUZZTIME=15s` par défaut) :

| Paquet | Cibles `testing.F` (`7`) | Propriétés et surfaces testées |
|---|---|---|
| `internal/budget` | `FuzzBudgetFailClosedInvariants` | Propriétés *fail-closed* CU/USD : jamais `Allowed == true` sans consentement, jamais `est > max`, immunité `NaN`/`Inf`/débordement `time.Duration`, monotonie du repli |
| `internal/report` | `FuzzParseNativeTitanCertificate` | Décodage JSON borné (`<= 64 KiB`), rejet des payloads corrompus ou surdimensionnés |
| `internal/remoteprobe` | `FuzzPlanAndProbeJSON` | Planification hors-ligne `R0..R3`, monotonicité `ExactBitlen`/`ExactBitlenLucas` et parsing borné `doctor`/`plan`/`extra` |
| `internal/colabcli` | `FuzzParseCLIsAndAgent`, `FuzzValidateRemoteWorkDirAndSSHHost` | Sorties non fiables `whoami`/`usage`/`sessions`/agent Python (sentinelles, Rich tracebacks) et validateurs anti-injection SSH/chemins |
| `internal/cli` | `FuzzParseArgs`, `FuzzParseIndexAndByteSize` | Parseur CLI manuel, matrice stricte de flags, suffixes décimaux d'indices et tailles octets |

---

## 4. Portes qualité locales (`0 CU / 0 USD`)

### Windows 11 (PowerShell 5.1 strict)

```powershell
# Depuis C:\Github\Fibonacci\Colab
powershell -NoProfile -ExecutionPolicy Bypass -File scripts\check.ps1
powershell -NoProfile -ExecutionPolicy Bypass -File scripts\check.ps1 -CoverageOnly
```

### Linux / WSL2 Ubuntu

```bash
# Depuis /mnt/c/Github/Fibonacci/Colab
bash scripts/check.sh
bash scripts/check.sh --coverage-only
# Ou via Makefile :
make check
make coverage-check
make fuzz-smoke
make stats
```

### Contrôles racine monorepo (`0 CU / 0 USD`)

```bash
# Depuis la racine Fibonacci/
go run scripts/verify_docs.go
go run scripts/verify_docs.go --self-test
go run scripts/verify_invariants.go --module colab
go run scripts/verify_invariants.go --module colab --self-test
```

---

## 5. Tests de fumée cloud réels (strictement opt-in)

Ces scripts refusent immédiatement de s'exécuter (`exit 2`) tant que la variable d'environnement d'autorisation n'est pas positionnée explicitement à `1`. Ils sont bannis des portes automatisées par `ZeroCUAutomatedGates`.

### Fumée Google Colab (`<= 0.35 CU`)

```bash
FIBCOLAB_LIVE_CU=1 bash scripts/remote_smoke_optin.sh
```

- Compile `fibcolab` en répertoire temporaire avec `-ldflags` (version scopée `Colab/v*` / repli `1.0.0` + commit).
- Vérifie `auth-check --auth adc --json` (`0 CU`), exécute `cross-verify 1M --gpu L4 --fallback-tier --merkle-chunk 16M --remote-fibc-verify --yes-spend-cu --timeout 4m --max-cu 0.35`, valide le JSON (`ok`, `REMOTE_DUAL_ENGINE_AGREEMENT`, `remote_purged`, `session_stopped`) via `python3 -c`, puis confirme via `auth-check --json` que la session créée est absente des sessions actives et orphelines.

### Fumée OpenSSH VM GPU (`<= 0.50 USD`)

```bash
FIBCOLAB_LIVE_SSH=1 \
  FIBCOLAB_SSH_HOST=<host> \
  FIBCOLAB_SSH_USER=<user> \
  FIBCOLAB_SSH_KEY=/chemin/absolu/id_ed25519 \
  FIBCOLAB_HOURLY_RATE_USD=1.50 \
  FIBCOLAB_SSH_TIMEOUT=5m \
  bash scripts/ssh_smoke_optin.sh
```

- Exécute d'abord un pré-contrôle hors-ligne `0 USD` (`campaign --provider ssh --profile B --steps 1M --dry-run --json`), puis lance `cross-verify 1M --provider ssh --max-usd 0.50 --timeout ${FIBCOLAB_SSH_TIMEOUT:-5m} --yes-spend-usd`, valide le JSON (`ok`, `REMOTE_DUAL_ENGINE_AGREEMENT`, `remote_purged`, `teardown_notice`) via `python3 -c`, et rappelle la résiliation manuelle de la VM chez le fournisseur.

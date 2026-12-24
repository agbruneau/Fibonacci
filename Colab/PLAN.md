# Plan d'Implémentation — `FibColab` (`Colab/`, `PRD.md` v1.2)

| Métadonnée | Valeur normative |
|---|---|
| **Spécification de référence** | [`PRD.md`](PRD.md) (**v1.2**, `2026-12-23`) |
| **Module Go & Emplacement** | `C:\Github\Fib\Colab` · `module github.com/agbruneau/Fib/Colab` (`go 1.26.1`, **`0` dépendance tierce Go**, **`0` `go.sum`**, **`0` `unsafe`**, **`0` `//nolint`** en production) |
| **Architecture DAG verrouillée** | **`9` paquets** (`8` applicatifs + `internal`), **`10` arêtes**, **`5` feuilles sans import interne** (`3` feuilles domaine pures : `budget`, `remoteprobe`, `report` + `2` feuilles I/O : `colabcli`, `bundle`) |
| **Granularité** | **`21` tâches atomiques** sur `4` jalons : **`C0`** (`T0.1`–`T0.7`), **`C1`** (`T1.1`–`T1.4`), **`C2`** (`T2.1`–`T2.5`), **`C3`** (`T3.1`–`T3.5`) |
| **Portes qualité (`0 CU`)** | Couverture globale **`> 90,0 %`** strict (`>= 95,0 %` sur `internal/budget` & `internal/remoteprobe`), `-race -shuffle=on -covermode=atomic`, `golangci-lint@v2.15.0`, `govulncheck@v1.7.0`, `python3 -m py_compile`, UTF-8 sans BOM + LF strict, `.ps1` ASCII 7 bits pur |
| **Validation finale opt-in** | Fumée `C3` (`L4 --fallback-tier`, `--timeout 4m --max-cu 0.35`) + comparaison cryptographique 3 voies / 4 moteurs **`F(10B)`** (`Google Colab T4 --high-mem` × `GPU local RTX 5080` × `CPU local fibcalc`) avec `TitanCert v1.1` + `CompareCerts` — **EXÉCUTÉE & PASS (`0,07 CU` total)** |
| **Référentiels monorepo** | [`../README.md`](../README.md) · [`../GPU/README.md`](../GPU/README.md) · [`../GPU/docs/adr/0001-architecture-fibtitan.md`](../GPU/docs/adr/0001-architecture-fibtitan.md) · [`notebooks/fibcolab_ondemand.ipynb`](notebooks/fibcolab_ondemand.ipynb) |

> **Convention d'hygiène Markdown :** les fichiers encore à créer dans `Colab/` (`.go`, `.py`, `.sh`, `.ps1`, `README.md`, `Makefile`, etc.) sont notés en code inline (`` `...` ``) ; seuls les fichiers présents sur disque et les ancres internes utilisent des liens Markdown afin de maintenir `0` lien relatif brisé dès `C0`.

---

## 1. Contraintes Globales & Contrats Inter-Jalons Figés

### 1.1 Contrats `google-colab-cli v0.8.1` (vérifiés à `0 CU` dans WSL2)

- **Résolution zéro-shell (`SEC-COL-03`)** : jamais `sh -c` ni `bash -lc`. Priorité : `FIBCOLAB_COLAB_BIN`, sinon `wsl.exe -e /usr/bin/printenv HOME` suivi de `wsl.exe -e /usr/bin/test -x` sur `[$HOME/.local/bin/colab, /usr/local/bin/colab, /usr/bin/colab]`. Contrôle de version via `colab version` (`--version` échoue `RC=2`).
- **Isolation & orphelins (`SEC-COL-02`)** : drapeaux globaux avant sous-commande (`--auth=adc --config /tmp/fibcolab-<id>.json`). Comme le serveur Colab masque le nom local (`[?] <endpoint>`) et que `colab stop --all` ignore les `[?]`, chaque `endpoint` créé est persisté atomiquement (`0600`) dans `~/.config/fibcolab/leases.json` (`--lease-file`), puis retiré après `colab stop -s <endpoint>` (`3` tentatives avec backoff `1s/3s/7s`).
- **Transport `ssh` $\to$ `exec` (`EF-COL-08`)** :
  - Canal principal `colab ssh -s <name> -- <argv...>` (`</dev/null`), avec tentative `colab ssh --force` sur `HTTP 429` avant bascule vers `colab exec`.
  - Repli `colab exec -s <name> --timeout 0 --env FIBCOLAB_SPEC_B64=...` (`--timeout 0` obligatoire car le défaut `v0.8.1` est `30.0 s` sans sortie).
  - Filtrage systématique des lignes `[colab] ...` (`auto_update` sur `stdout`) et encadrement sentinelle de la sortie JSON de `remote_agent.py` (`__FIBCOLAB_JSON_BEGIN__` / `__FIBCOLAB_JSON_END__`).
  - `colab upload` (`contents.py`) ne fait ni `mkdir -p` ni `chmod` : pré-créer les répertoires et appliquer `chmod +x` après envoi. Ne jamais utiliser `colab upload` pour la graine Ed25519 (écriture directe en `0600` dans `/dev/shm` `0700` via `remote_agent.py` / `ssh`).
  - `colab download` ré-sérialise les `.json` (`json.dumps(..., indent=2)`) : ne jamais calculer de `SHA-256` sur un `.json` téléchargé via `colab download`.
  - Support de `colab new --high-mem` et `colab usage` (`0 CU`).

### 1.2 Contrats Moteurs `CPU/` & `GPU/` (post-`12c6080`)

- **Parité Merkle obligatoire (`C5`)** : propager explicitement `--merkle-chunk <0|1M..64M>` (défaut `16M` quand certificat actif) aux deux moteurs (`fibcalc -merkle-chunk` et `fibtitan --merkle-chunk`), évitant l'écart de défaut (`16M` vs `0`) qui ferait échouer `CompareCerts` en code `3`.
- **Clé Ed25519** : graine brute `32 o` générée localement (`0600` direct en `/dev/shm` + `shred`/`unlink`), clé publique locale `<local.pub>` au format `32` octets bruts ou `64` hex ([`../GPU/internal/oracle/ed25519.go`](../GPU/internal/oracle/ed25519.go)).
- **Contrats `fibcalc`** : `-n <N_dec>` en décimal strict sans suffixe/`_`, `-algo fast` explicite (défaut réel `all`), `-timeout <T>` explicite (défaut réel `5m`), `-memory-limit <int>[K|M|G|T]` strict (attention : `0 < limit < 48G` active le mode NTT Compact plus lent), jamais `-d` avec `-q`/`-format sci`, normalisation du code `3` (divergence ou échec `-verify`/`-cert-out`/`-compare-cert`). `--with-gmp` différé hors `C0–C3`.
- **Contrats `fibtitan`** : `--timeout <T>` explicite (défaut réel `120m`), `-o *.fibc` sans `--format sci` ([`../GPU/internal/cli/parse.go`](../GPU/internal/cli/parse.go)), `--engine auto` pour `N <= 50M`.
- **Encodage JSON** : `json:",string"` **inconditionnel** sur tous les champs `uint64` de `internal/report` ; le fichier `.cert.json` rapatrié conserve le schéma JSON natif `TitanCert` (`uint64` entiers) exigé par `fibtitan verify` et `fibcalc -verify`.
- **Binaires natifs hôte (`C3`)** : `internal/bundle` fournit à la fois le cross-build `linux/amd64` (pour Colab) et la résolution/compilation native hôte (`runtime.GOOS`, `.exe` sous Windows 11) pour la re-vérification locale et les tests `FakeClient`.

### 1.3 Vecteurs Dorés Statiques (`F(0)..F(10T)`) & Référence `F(10B)`

Les tests automatisés verrouillent `internal/remoteprobe` contre les vecteurs dimensionnels statiques de `GPU/` (`GPU/PRD.md` §2.4, voir [`../GPU/README.md`](../GPU/README.md)) (et ne lancent `fibtitan plan --json` en direct que pour `N <= 50M` afin de rester CI-safe sur GitHub Actions) :

| Palier $N$ | `bitlen` exact | `limbs` | `S_FIBC` (octets) | Régime Colab `L4` (`2,50 Gio` feuille, `52 Gio` RAM) |
|---|---:|---:|---:|---|
| `0` | `0` | `0` | `24` | `R0` (`inproc`) |
| `93` | `64` | `1` | `32` | `R0` (`inproc`) |
| `94` | `65` | `2` | `40` | `R1` (`inproc`) |
| `1_000_000` (`1M`) | `694 241` | `10 848` | `86 808` | `R1` (`inproc`) |
| `50_000_000` (`50M`) | `34 712 095` | `542 377` | `4 339 040` | `R1` (`inproc`) |
| `1_000_000_000` (`1B`) | `694 241 913` | `10 847 530` | `86 780 264` | `R2` `0-spill` |
| `10_000_000_000` (`10B`) | `6 942 419 136` | `108 475 299` | `867 802 416` | `R2` `0-spill` (`CPU/` OK sur `L4`/`A100`, exclu `T4` `12,7 Gio`) |
| `100_000_000_000` (`100B`) | `69 424 191 362` | `1 084 752 991` | `8 678 023 952` | `R3` `100 %` RAM sur `L4`/`A100` |
| `1_000_000_000_000` (`1T`) | `694 241 913 630` | `10 847 529 901` | `86 780 239 232` | `R3` conditionnel sonde `/tmp >= 197 Gio` |
| `2_000_000_000_000` (`2T`) | `1 388 483 827 261` | `21 695 059 801` | `173 560 478 432` | Rejet pré-vol `ExitRuntimeIO = 4` sur Colab standard |
| `10_000_000_000_000` (`10T`) | `6 942 419 136 306` | `108 475 299 005` | `867 802 392 064` | Rejet pré-vol `ExitRuntimeIO = 4` |

Empreintes vérifiées de référence `F(10B)` ([`../README.md`](../README.md), `--merkle-chunk 16M`) : `M1 = 6913710879381407361`, `M2 = 2906778216089848510`, `fibc_sha256 = 725499faec5be51a9b92be7583ddbc1103573e68a5b6ce07b095bbf93d3d4217`, `boundary_sha256 = 2f7d7597eae91a99b3a04ca1ea6a7dce018025ff6a384722815acf818397ed9d`, `merkle_root_sha256 = fa794b84144488d5fb07b5a3443aa8677c52f54eb70bc10ad5d8d61ef40dd52d`, `sci(34) = 1.413521229614702456409615186418409e+2089876402`.

---

## 2. Jalon `C0` — Socle Go `0-dep`, Feuilles Pures, CLI de Base & Portes Qualité (`0 CU`)

| Statut / ID | Tâche | Fichiers | Critères de test & couverture |
|---|---|---|---|
| `[x]` **`T0.1`** | **Squelette module & outils** | `Colab/go.mod`, `Colab/.gitignore`, `Colab/.golangci.yml`, `Colab/Makefile`, `Colab/scripts/tools.env` | `go list -m all` retourne 1 seule ligne (`github.com/agbruneau/Fib/Colab`), `0` `go.sum`, `/coverage.*` ancré + `*.seed`/`*.pub`/`*.cert.json`, `tools.env` synchronisé (`v2.15.0`/`v1.7.0`), sélection auto Go `>= 1.26.1` dans `Makefile`. |
| `[x]` **`T0.2`** | **Feuille pure #1 : `internal/budget`** | `Colab/internal/budget/{doc,budget,budget_test}.go` | Barèmes `L4 = 3,09`, `A100 = 13,10` (rejet autres paliers sans `--burn-rate`), `DeriveTimeout` (`2m` `probe`/petits `N`, `3m` courts, plafond `50m`), `CheckBudget` (`--yes-spend-cu`, `--max-cu` défaut **`10.0`**, borne serrée fumée `L4 4m <= 0,35 CU`, runs `A100` jusqu'à `~44 min <= 10,0 CU`), liste blanche `--gpu`, ordre descendant `--fallback-tier`. **Couverture `>= 95,0 %`** (mesurée **`98,7 %`**). |
| `[x]` **`T0.3`** | **Feuille pure #2 : `internal/remoteprobe`** | `Colab/internal/remoteprobe/{doc,probe,probe_test}.go` | `ExactBitlen` 128 bits (`bits.Mul64`, `0` `float64`), `EstimateFIBCBytes`, réplication `CalibrateGPULeafLimbs` ([`../GPU/internal/sysinfo/plan.go`](../GPU/internal/sysinfo/plan.go)), parseurs JSON `fibtitan doctor`/`plan` + sonde complémentaire (`nvcc`, `g++`, `make`, `objdump`, `ldd`, `nproc`, `bash`, `avx2`/`bmi2`, `/dev/shm`, `stat -f /tmp`, `io_uring`, `PUNCH_HOLE`), faisabilité (`N >= 2T` rejet `4`, `/tmp < PeakDisk + 35 Gio` rejet `4`, garde RAM `CPU/` `F(10B)` sur `T4`). Verrouillé par vecteurs dorés `F(0)..F(10T)` + test live `fibtitan plan --json` limité à `N <= 50M`. **Couverture `>= 95,0 %`** (mesurée **`99,7 %`**). |
| `[x]` **`T0.4`** | **Feuille pure #3 : `internal/report`** | `Colab/internal/report/{doc,report,report_test}.go` | Schéma JSON canonique avec `json:",string"` inconditionnel sur tous les `uint64`, niveaux de preuve (`LOCAL_FIBC_VERIFIED_END_TO_END`, `REMOTE_DUAL_ENGINE_AGREEMENT`, `REMOTE_CERT_CONSISTENT`), structures `CPU × GPU` et 3 voies `F(10B)`, écriture atomique `.tmp` + `os.Rename`. **Couverture `> 90,0 %`** global. |
| `[x]` **`T0.5`** | **Parseur CLI & point d'entrée (`plan`/`version`/`help`)** | `Colab/internal/cli/{doc,parse,format,cli_test}.go`, `Colab/cmd/fibcolab/{main,main_test}.go` | Parseur manuel sans `flag` global, tous les drapeaux de [`PRD.md`](PRD.md) §6.2, rejet `--tpu` et `--with-gmp` (`ExitUsage = 2`), validation `--session` (`^[a-z0-9][a-z0-9-]{1,30}$`), `ParseIndex` strict (`k`/`m`/`b`/`g`/`t`, `_`), codes `ARC-07` `{0,2,3,4,5}`. |
| `[x]` **`T0.6`** | **Bijection DAG & invariants dépôt** | `Colab/internal/arch_test.go`, `Colab/internal/invariants_test.go` | Verrouillage exact `9` paquets / `10` arêtes / `5` feuilles (`3` pures + `2` I/O), `0` dep / `0` `go.sum`, `0` `unsafe`, `0` `//nolint` en prod, `0` import vers `CPU`/`GPU`, `SEC-EXEC-01` (zéro `sh -c`/`bash -lc` en prod Go), UTF-8 sans BOM + LF, PS 5.1 7-bit ASCII, `MarkdownLinksValid`, `0 CU` dans tous les tests + tests négatifs prouvant que chaque garde échoue sur violation synthétique. |
| `[x]` **`T0.7`** | **Portes qualité Windows & WSL2 (`0 CU`)** | `Colab/scripts/check.ps1`, `Colab/scripts/check.sh` | `check.ps1` : PS 5.1 ASCII 7 bits pur, `StrictMode`, `try-finally` purge `coverage.out`, `-coverprofile` sans `=`, `InvariantCulture`, `-race`. `check.sh` : `ensure_go_toolchain` (Go `>= 1.26.1` face à `/usr/bin/go` `1.22.2` WSL2), `trap EXIT`, `-race -shuffle=on -covermode=atomic`, seuils bloquants `> 90,0 %` global et `>= 95,0 %` sur `budget`/`remoteprobe`, `golangci-lint`, `govulncheck`, `py_compile`. |

---

## 3. Jalon `C1` — Transport `colabcli` (`v0.8.1`) & Packaging Local `bundle` (`0 CU` en tests)

| Statut / ID | Tâche | Fichiers | Critères de test & couverture |
|---|---|---|---|
| `[x]` **`T1.1`** | **Runner Python embarqué (`remote_agent.py`)** | `Colab/internal/colabcli/embedded/remote_agent.py` | Python 3.10+ stdlib uniquement (`<= 140` lignes) : exécution `subprocess.run(argv, check=False)` décodée depuis `FIBCOLAB_SPEC_B64` (`0` shell), sonde atomique VM (`nvcc`, `g++`, `make`, `objdump`, `ldd`, `nproc`, `bash`, `avx2`/`bmi2`, `/dev/shm`, `stat -f /tmp`, `io_uring`, `PUNCH_HOLE`), création directe `0600` de la graine Ed25519 en `/dev/shm` (`os.open(..., 0o600)` dans dossier `0700`), encadrement de la sortie JSON par marqueur sentinelle. Validé par `python3 -m py_compile` et tests unitaires locaux. |
| `[x]` **`T1.2`** | **Registre de baux & parseurs `v0.8.1`** | `Colab/internal/colabcli/{doc,client,parse,leases}.go` | Interface `colabcli.Client` ; filtrage des bannières `[colab] ...` ; parseurs exacts de `colab version`, `colab whoami` (`4` scopes ADC), `colab usage` (solde/taux/assignations), `colab sessions` (`[<name|?>] <endpoint> \| Hardware: ... \| Shape: ... \| Variant: ...`, préfixes réels `m-\|gpu-\|tpu-`) ; registre `leases.json` atomique (`0600`) pour recenser les `endpoint` et identifier les orphelins `[?] <endpoint>`. |
| `[x]` **`T1.3`** | **Implémentation WSL2/Linux & `FakeClient`** | `Colab/internal/colabcli/{wsl_client,fake_client,colabcli_test}.go` | Résolution zéro-shell (`FIBCOLAB_COLAB_BIN`, sinon `/usr/bin/printenv HOME` + `/usr/bin/test -x`), `wsl.exe -e <abs_path> --auth=<mode> --config <cfg> ...`, `NewSession` (`--high-mem`), `StopSession` (`3` tentatives backoff `1s/3s/7s`), `RunSSH` (`</dev/null`, retry `--force` sur `HTTP 429` avant repli `RunExec --timeout 0`), `Upload`, `Download` borné par `io.LimitReader`. `FakeClient` simulant nominaux + `401`/`403`/`400`/`404`/`429`/bannières `[colab]`/orphelins/retry `stop`/`SIGINT`. **Couverture `> 90,0 %`**. |
| `[x]` **`T1.4`** | **Packaging local `internal/bundle`** | `Colab/internal/bundle/{doc,bundle,bundle_test}.go` | `BuildLocalLinuxArtifacts` (`GOOS=linux GOARCH=amd64 CGO_ENABLED=0` : `fibcalc` `-pgo=auto`, `fibtitan`, archive déterministe `engines.tar.gz` en mémoire Go avec timestamps à `0` et `SHA-256` stable excluant `GPU/build/` et `tests/`) + `BuildLocalHostArtifacts` (`GOOS=runtime.GOOS`, `.exe` sous Windows 11). Tests vérifiant le déterminisme `SHA-256`, l'exclusion de `tests/`/`build/` et la résolution native Windows/Linux. |

---

## 4. Jalon `C2` — Orchestrateur Complet, CLI Finale & Intégration Locale Réelle (`0 CU`)

| Statut / ID | Tâche | Fichiers | Critères de test & couverture |
|---|---|---|---|
| `[x]` **`T2.1`** | **Bail de session & normalisation `ARC-07`** | `Colab/internal/orchestrator/{doc,lease,exitnorm}.go` | `SessionLease` garantissant `colab stop` (`context.Background()` `30s`, gestion `SIGINT`/`SIGTERM`, panique, mise à jour `leases.json`) + réconciliation des orphelins au démarrage ; normalisation exhaustive des codes de sortie `fibcalc` (`0->0`, `1->4`, `2->5`, `3->3`, `4->4`, `130->5`) et `fibtitan` (`2` distant `-> 4`). |
| `[x]` **`T2.2`** | **Workflows `auth-check`, `plan`, `probe`, `session`, `stop`** | `Colab/internal/orchestrator/{orchestrator,probe,session}.go` | `AuthCheck` (`0 CU`, scopes ADC + `usage` + orphelins), `Plan` (`0 CU`), `Probe` (sonde `fibtitan doctor`/`plan` + outils `EF-COL-03` + purge + `stop`), `Session` (`up`/`status`/`url`/`stop`, `--ttl <= 50m`, `--high-mem`), `Stop` (`-s`/`--orphans` via `leases.json`/`--all`). |
| `[x]` **`T2.3`** | **Workflows `run` (`gpu`/`cpu`) & `cross-verify`** | `Colab/internal/orchestrator/{run,crossverify}.go` | Cache distant `/content/fibcolab/cache/<sha256>/`, build `-arch=native` + auto-test `1M` (`EF-COL-04`, repli `--fallback-cpu`), graine Ed25519 `32 o` générée localement écrite directement `0600` en `/dev/shm` + `shred`/`unlink`, `--merkle-chunk 16M` propagé aux deux moteurs, `run --mode cpu` signé `TitanCert v1.1`, `cross-verify` par `TitanCert` + `CompareCerts` (`0 o` `.fibc` disque par défaut) + opt-in `--remote-fibc-verify` séquentiel (`fibtitan verify --merkle-chunk <M> --merkle-root <root>`), `--checkpoint`, `--export-notebook`, `--pull-fibc` borné par `--max-pull-bytes`, purge `D-08` et re-vérification locale native (`--verify-pubkey <local.pub> --require-ed25519`). |
| `[x]` **`T2.4`** | **Branchement CLI complet** | `Colab/internal/cli/{run,cli_test}.go`, `Colab/cmd/fibcolab/main.go` | Câblage de toutes les sous-commandes (`auth-check`, `plan`, `probe`, `run`, `cross-verify`, `session`, `stop`, `version`, `help`), rendu texte et `--json`, codes `ARC-07`, gestion des signaux OS. |
| `[x]` **`T2.5`** | **Intégration E2E locale réelle (`0 CU`)** | `Colab/internal/orchestrator/{orchestrator_test,local_e2e_test}.go` | Tests unitaires de tous les chemins nominaux et d'erreur + `local_e2e_test.go` exécutant les **vrais** binaires natifs hôte `fibcalc[.exe]` et `fibtitan[.exe]` sous `FakeClient` sur `F(0)`, `F(93)`, `F(94)`, `F(100_000)` : prouve `TitanCert v1.1` Ed25519, `--merkle-chunk 16M`, `CompareCerts: MATCH`, `VERIFIED_END_TO_END`, parité `SHA-256` `.fibc` et `0 o` résiduel (`D-08`) sous Windows 11 et Linux/WSL2. |

---

## 5. Jalon `C3` — Notebook Compagnon, Intégration Monorepo & Validation 3 Voies `F(10B)`

| Statut / ID | Tâche | Fichiers | Critères d'acceptation |
|---|---|---|---|
| `[x]` **`T3.1`** | **Notebook compagnon & guide utilisateur** | [`notebooks/fibcolab_ondemand.ipynb`](notebooks/fibcolab_ondemand.ipynb), `Colab/README.md` | Notebook JSON valide (`nbformat 4.5`, pure LF, `python3 -m json.tool` OK, cellules `# @title`, garde `0` Drive, sonde matérielle, build `-arch=native`, calcul croisé `TitanCert v1.1` + `CompareCerts`, purge `finally:` `D-08`). `Colab/README.md` en français canadien avec `0` lien brisé. |
| `[x]` **`T3.2`** | **Script de fumée réelle opt-in (`<= 0,35 CU`)** | `Colab/scripts/remote_smoke_optin.sh` | Refus immédiat sans `FIBCOLAB_LIVE_CU=1` ; applique la surcharge serrée `--fallback-tier --timeout 4m --max-cu 0.35` (vs défaut global `10.0`) sur `fibcolab cross-verify 1M --gpu L4 --fallback-tier --merkle-chunk 16M --remote-fibc-verify --timeout 4m --yes-spend-cu --max-cu 0.35 --json`, vérifie `REMOTE_DUAL_ENGINE_AGREEMENT` et confirme `0` session résiduelle via `colab --auth=adc sessions`. **PASS (`0,03–0,04 CU`)**. |
| `[x]` **`T3.3`** | **Gardes d'isolation `CPU/` & `GPU/`** | [`../CPU/internal/invariants_test.go`](../CPU/internal/invariants_test.go), [`../GPU/internal/invariants_test.go`](../GPU/internal/invariants_test.go) | Ajout de `"github.com/agbruneau/Fib/Colab"` dans `neighborModulePrefixes` (zéro modification du code de production de `CPU/` ou `GPU/`). |
| `[x]` **`T3.4`** | **Intégration racine monorepo & CI (`0 CU`)** | [`../.gitattributes`](../.gitattributes), [`../Makefile`](../Makefile), [`../scripts/check.ps1`](../scripts/check.ps1), [`../scripts/check.sh`](../scripts/check.sh), [`../.github/workflows/ci.yml`](../.github/workflows/ci.yml), [`../README.md`](../README.md) | Ajout `*.py`/`*.ipynb` LF dans `.gitattributes` ; synchro 3 voies `tools.env` (`CPU/` + `GPU/` + `Colab/`) ; cible `check-colab` dans `Makefile` ; exécution de `Colab/scripts/check.{ps1,sh}` depuis la racine (`0 CU`) ; job CI `colab-gate` (`ubuntu-latest` + `windows-latest`, `0 CU`) ; mise à jour de [`../README.md`](../README.md) avec `Colab/` et les résultats 3 voies `F(10B)`. |
| `[x]` **`T3.5`** | **Validation réelle Colab & comparaison 3 voies `F(10B)`** | Exécution live opt-in + mise à jour des mesures `[MESURÉ]` dans [`PRD.md`](PRD.md) §8.2 et [`../README.md`](../README.md) | **EXÉCUTÉE & PASS** : parité cryptographique bit-exacte sur les `4` moteurs (`0,04 CU` sur `T4 --high-mem`, `0,07 CU` total campagne, `0` session résiduelle). Voir journal §7. |

### 5.1 Protocole de validation cryptographique 3 voies `F(10,000,000,000)` (`10B`)

Exécuté dans un répertoire temporaire local nettoyé après vérification (aucun `.fibc` ou `.cert.json` laissé dans l'arbre Git) :

1. **Fumée `C3` (`L4 --fallback-tier`, `<= 0,35 CU`)** :
   ```bash
   FIBCOLAB_LIVE_CU=1 bash Colab/scripts/remote_smoke_optin.sh
   ```
   Consigne les caractéristiques réelles de la VM Colab (`nvcc 13.0.88`, `g++ 13.3.0`, `/tmp`, `io_uring`, build `-arch=native` sur `sm_75`) dans [`PRD.md`](PRD.md) §8.2.
2. **Voie 1 — Google Colab (`L4` ou `T4 --high-mem`, `50,99 Gio` RAM)** :
   ```bash
   fibcolab cross-verify 10B --gpu L4 --fallback-tier --high-mem --merkle-chunk 16M \
     --challenge-primes 32 --yes-spend-cu --max-cu 10.0 \
     --cert-out /tmp/f10b_3way/colab_10b.cert.json \
     --report-out /tmp/f10b_3way/colab_10b.report.json --json
   ```
   *(Exécuté sur `Tesla T4 --high-mem` suite au `HTTP 503` temporaire sur `L4`/`A100`/`G4`/`H100` : `fibtitan-cuda` `sm_75` + `fibcalc -algo fast`, `0,04 CU`.)*
3. **Voie 2 — GPU local (`RTX 5080`, `0 CU`)** :
   ```bash
   GPU/build/fibtitan calc 10B --engine cuda --format sci -p 34 \
     --merkle-chunk 16M --challenge-primes 32 \
     --cert-out /tmp/f10b_3way/local_gpu_10b.cert.json --json
   ```
4. **Voie 3 — CPU local (`fibcalc`, `0 CU`)** :
   ```bash
   CPU/build/fibcalc -n 10000000000 -algo fast -format sci -precision 34 \
     -merkle-chunk 16M -challenge-primes 32 \
     -cert-out /tmp/f10b_3way/local_cpu_10b.cert.json
   ```
5. **Assertions cryptographiques 3 voies (toutes code de sortie `0`)** :
   - `CPU/build/fibcalc -verify /tmp/f10b_3way/colab_10b.cert.json -compare-cert /tmp/f10b_3way/local_gpu_10b.cert.json` $\implies$ `CERT_COMPARE: MATCH`
   - `CPU/build/fibcalc -verify /tmp/f10b_3way/colab_10b.cert.json -compare-cert /tmp/f10b_3way/local_cpu_10b.cert.json` $\implies$ `CERT_COMPARE: MATCH`
   - `CPU/build/fibcalc -verify /tmp/f10b_3way/local_gpu_10b.cert.json -compare-cert /tmp/f10b_3way/local_cpu_10b.cert.json` $\implies$ `CERT_COMPARE: MATCH`
   - Parité `64/64` hex sur `fibc_sha256` (`725499fa...4217`), `boundary_sha256` (`2f7d7597...ed9d`), `merkle_root_sha256` (`fa794b84...dd52d`), `M1` (`6913710879381407361`), `M2` (`2906778216089848510`), `bitlen` (`6942419136`), `limbs` (`108475299`) et `sci` (`P = 7, 15, 34`).
6. **Contrôle final d'arrêt VM & nettoyage** :
   - `wsl -e bash -lc 'colab --auth=adc sessions'` confirme **`0` session active**.
   - Suppression complète de `/tmp/f10b_3way`.

---

## 6. Matrice Récapitulative des Portes Qualité (`0 CU`)

| Porte | Commande exacte | Critères bloquants |
|---|---|---|
| **Windows PowerShell 5.1 (`Colab/`)** | `powershell -NoProfile -ExecutionPolicy Bypass -File Colab\scripts\check.ps1` | `go vet`, `go test -race -shuffle=on -covermode=atomic`, couv. `> 90,0 %` global & `>= 95,0 %` (`budget`, `remoteprobe`), `golangci-lint@v2.15.0`, `govulncheck@v1.7.0`, `0` artefact résiduel, `0 CU`. |
| **WSL2 / Linux (`Colab/`)** | `wsl -e bash -lc 'cd /mnt/c/Github/Fib/Colab && bash scripts/check.sh'` | Idem + `ensure_go_toolchain` (`>= 1.26.1`), `python3 -m py_compile internal/colabcli/embedded/remote_agent.py`, validation JSON de `notebooks/fibcolab_ondemand.ipynb`, `0 CU`. |
| **Monorepo complet Windows** | `powershell -NoProfile -ExecutionPolicy Bypass -File scripts\check.ps1` | Synchro 3 voies `tools.env` + liens Markdown racine + `CPU/` + `GPU/` + `Colab/` + `test-interop.ps1` (`0 CU`). |
| **Monorepo complet WSL2 / Linux** | `wsl -e bash -lc 'cd /mnt/c/Github/Fib && bash scripts/check.sh'` | Synchro 3 voies `tools.env` + liens Markdown racine + `CPU/` + `GPU/` (Go + C++20 ASan/TSan/gcov + CUDA) + `Colab/` + `test-interop.sh` (`0 CU`). |

---

## 7. Journal de Validation Mesurée (`C0`–`C3` & `F(10B)`)

| Vérification (`2026-12-23`) | Verdict | Mesures vérifiées |
|---|---|---|
| **Porte Windows (`Colab/scripts/check.ps1`)** | **PASS (`0 CU`)** | `-race -shuffle=on`, `golangci-lint@v2.15.0` (`0` issue), `govulncheck@v1.7.0` (`0` vuln), couverture globale **`91,1 %`** (`> 90,0 %`), `internal/budget` **`98,7 %`**, `internal/remoteprobe` **`99,7 %`**, `0` résiduel. |
| **Porte WSL2 (`Colab/scripts/check.sh`)** | **PASS (`0 CU`)** | `go1.27.5`, `python3 -m py_compile` PASS, `-race -shuffle=on`, `0` issue, `0` vuln, couverture globale **`91,0 %`**, `internal/budget` **`98,7 %`**, `internal/remoteprobe` **`99,7 %`**. |
| **Fumée réelle `C3` (`remote_smoke_optin.sh`)** | **PASS (`0,03–0,04 CU`)** | `--gpu L4 --fallback-tier --timeout 4m --max-cu 0.35` $\to$ `Tesla T4` (`sm_75`, `nvcc 13.0.88`, `0` warning `-Werror all-warnings`, `F(1M)` self-test PASS, `REMOTE_DUAL_ENGINE_AGREEMENT`, `ed25519_verified=true`, `remote_fibc_verified=true`, `0` session résiduelle). |
| **Comparaison 3 voies / 4 moteurs `F(10B)`** | **PASS (`0,04 CU` ; `0,07 CU` total campagne)** | Parité cryptographique **bit-exacte** (`CERT_COMPARE: MATCH` × 3, `ed25519_verified=true`, `64/64` hex `fibc_sha256` / `boundary_sha256` / `merkle_root_sha256` `16 MiB`, `sci P=7/15/34`) :<br>• Colab `T4 --high-mem` (`50,99 Gio` RAM) `fibtitan-cuda` (`sm_75`, `R2`, `0` spill) : **`11,04 s`** (`11 037 ms`, `peak_ram 1,86 Gio`)<br>• Colab `T4 --high-mem` `fibcalc -algo fast` : **`40,61 s`** (`40 611 ms`, `peak_ram 12,29 Gio`)<br>• GPU local `RTX 5080` (`sm_120`, `R2`, `0` spill) : **`2,03 s`** (`2 032 ms` moteur / `2 249 ms` wall, `0 CU`)<br>• CPU local (`Core Ultra 9 275HX`, `fibcalc -algo fast`) : **`9,54 s`** (`9 538 ms` wall, `0 CU`)<br>• Solde CU : `6 285,56` $\to$ **`6 285,49 CU`** (**`0,07 CU` au total**), **`0` session résiduelle** (`colab --auth=adc sessions`). |
